package login

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/oidc"
)

type noInput struct{ t *testing.T }

func (r noInput) Read([]byte) (int, error) {
	r.t.Error("login read stdin")
	return 0, io.EOF
}

func runLogin(t *testing.T, c *loginCommander, args ...string) (string, error) {
	t.Helper()
	cmd := newLoginCmd(c)
	cmd.SetArgs(append([]string{}, args...))
	cmd.SetIn(noInput{t})
	var out, diagnostics bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&diagnostics)
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err := cmd.ExecuteContext(ctx)
	if diagnostics.Len() != 0 {
		t.Errorf("unexpected stderr: %s", &diagnostics)
	}
	return out.String(), err
}

func configureLogin(t *testing.T, visit http.HandlerFunc) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvOIDCClientID, "test-client")
	t.Setenv(config.EnvAPIKey, "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/openid-configuration" {
			base := "http://" + r.Host
			_, _ = fmt.Fprintf(w, `{"issuer":%[1]q,"authorization_endpoint":"%[1]s/authorize?existing=value","token_endpoint":"%[1]s/token","device_authorization_endpoint":"%[1]s/device","revocation_endpoint":"%[1]s/revoke"}`, base)
			return
		}
		if r.Method != http.MethodPost || r.ParseForm() != nil || r.PostForm.Get("client_id") != "test-client" {
			t.Errorf("unexpected issuer request: %s %s", r.Method, r.URL.Path)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		visit(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(config.EnvOIDCIssuer, srv.URL+"/")
}

func loginAPI(t *testing.T, account string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/users/me" || r.Header.Get("Authorization") != "Bearer access-secret" {
			t.Error("expected to verify the candidate token, not any configured key")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprintf(w, `{"id":"user_123","email":"person@example.com","accountContext":%s}`, account)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(config.EnvAPIURL, srv.URL)
	return srv.URL
}

func TestBrowserLogin(t *testing.T) {
	apiURL := loginAPI(t, `{"kind":"personal"}`)
	authorization := make(chan struct{ challenge, redirect string }, 1)
	var requests, revocations atomic.Int32
	configureLogin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/revoke" {
			revocations.Add(1)
			accounts, err := config.LoadAccounts(apiURL)
			current := accounts.Grants["personal"]
			if r.PostForm.Get("token") != "previous-refresh" || err != nil || current == nil || current.RefreshToken != "refresh-secret" {
				t.Error("old grant was not revoked after saving the new login")
			}
			return
		}
		requests.Add(1)
		var auth struct{ challenge, redirect string }
		select {
		case auth = <-authorization:
		default:
			t.Error("unexpected token request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.URL.Path != "/token" || r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("code") != "auth-code" || r.PostForm.Get("redirect_uri") != auth.redirect {
			t.Errorf("unexpected exchange request: %s %v", r.URL.Path, r.PostForm)
		}
		verifier := r.PostForm.Get("code_verifier")
		hash := sha256.Sum256([]byte(verifier))
		if len(verifier) != 43 || base64.RawURLEncoding.EncodeToString(hash[:]) != auth.challenge {
			t.Error("code verifier does not match the S256 challenge")
		}
		idClaims := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"person@example.com"}`))
		_, _ = fmt.Fprintf(w, `{"access_token":"access-secret","refresh_token":"refresh-secret","token_type":"bearer","expires_in":3600,"id_token":"header.%s.sig"}`, idClaims)
	})
	issuer, clientID, err := config.OIDC()
	if err != nil {
		t.Fatal(err)
	}
	previous := &config.Session{Issuer: issuer, ClientID: clientID, RefreshToken: "previous-refresh", APIURL: apiURL, UserID: "user_123", Account: config.Account{Kind: "personal"}}
	if err := config.UpdateAccounts(t.Context(), apiURL, func(a *config.Accounts, _ **config.Session) (bool, error) {
		a.Active, a.UserID, a.Grants["personal"] = "personal", previous.UserID, previous
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvAPIKey, "env-secret")
	c := &loginCommander{openBrowser: func(raw string) error {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("existing") != "value" || q.Get("state") == "" || q.Get("scope") != oidc.PersonalScopes {
			t.Fatalf("unexpected authorization URL: %s", raw)
		}
		redirect := q.Get("redirect_uri")
		authorization <- struct{ challenge, redirect string }{q.Get("code_challenge"), redirect}
		if !strings.HasPrefix(redirect, "http://127.0.0.1:") || !strings.HasSuffix(redirect, "/callback") {
			t.Fatalf("not a loopback callback: %s", redirect)
		}
		for _, tc := range []struct {
			query url.Values
			code  int
		}{
			{url.Values{"error": {"access_denied"}, "state": {"wrong-state"}}, http.StatusBadRequest},
			{url.Values{"code": {"wrong-issuer"}, "state": {q.Get("state")}, "iss": {"https://unrelated.example"}}, http.StatusBadRequest},
			{url.Values{"code": {"auth-code"}, "state": {q.Get("state")}}, http.StatusOK},
		} {
			resp, err := http.Get(redirect + "?" + tc.query.Encode())
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != tc.code {
				t.Errorf("callback status = %d, want %d", resp.StatusCode, tc.code)
			}
		}
		return nil
	}}
	out, err := runLogin(t, c)
	if err != nil || !strings.Contains(out, "Account: Personal") || !strings.Contains(out, "person@example.com") || !strings.Contains(out, "HYPERBOLIC_API_KEY is still active") || strings.Contains(out, "-secret") {
		t.Fatalf("login = %q, %v", out, err)
	}
	a, err := config.LoadAccounts(apiURL)
	s := a.Grants["personal"]
	if err != nil || a.Active != "personal" || s == nil || s.AccessToken != "access-secret" || s.RefreshToken != "refresh-secret" || s.ClientID != "test-client" || s.Issuer != c.issuer {
		t.Fatalf("login did not persist the expected session: %v", err)
	}
	if requests.Load() != 1 || revocations.Load() != 1 {
		t.Errorf("token requests = %d, revocations = %d; want one each", requests.Load(), revocations.Load())
	}
}

func TestDeviceLogin(t *testing.T) {
	apiURL := loginAPI(t, `{"kind":"organization","organization":{"id":"org_acme","slug":"acme","name":"Acme"}}`)
	var polls atomic.Int32
	configureLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/device":
			if r.PostForm.Get("scope") != oidc.OrganizationScopes {
				t.Error("device authorization did not request login scopes")
			}
			_, _ = io.WriteString(w, `{"device_code":"device-secret","user_code":"ABC-123","verification_uri":"https://clerk.example/device","verification_uri_complete":"https://clerk.example/device?code=ABC-123","expires_in":600,"interval":1}`)
		case "/token":
			if r.PostForm.Get("grant_type") != oidc.DeviceGrant || r.PostForm.Get("device_code") != "device-secret" {
				t.Error("invalid device grant")
			}
			if polls.Add(1) == 1 {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":"authorization_pending"}`)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"access-secret","refresh_token":"refresh-secret","expires_in":3600}`)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	})
	if err := config.UpdateAccounts(t.Context(), apiURL, func(a *config.Accounts, _ **config.Session) (bool, error) {
		a.Active, a.UserID = "personal", "user_123"
		a.Grants["personal"] = &config.Session{LoginID: "personal", APIURL: apiURL, UserID: a.UserID, RefreshToken: "personal-refresh", Account: config.Account{Kind: "personal"}}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveKey("saved-secret"); err != nil {
		t.Fatal(err)
	}
	out, err := runLogin(t, &loginCommander{openBrowser: func(string) error {
		t.Fatal("device login attempted to open a local browser")
		return nil
	}}, "--device", "--orgs")
	if err != nil || !strings.Contains(out, "Authorized: Acme") || !strings.Contains(out, "Still selected: Personal") || !strings.Contains(out, "saved API key is still active") || !strings.Contains(out, "https://clerk.example/device\n") || !strings.Contains(out, "device?code=ABC-123") || strings.Contains(out, "-secret") {
		t.Fatalf("device login = %q, %v", out, err)
	}
	if n := polls.Load(); n != 2 {
		t.Errorf("token requests = %d, want pending then success", n)
	}
	if a, err := config.LoadAccounts(apiURL); err != nil || a.Active != "personal" || len(a.Grants) != 2 || a.Grants["org_acme"] == nil || a.Grants["org_acme"].AccessToken != "access-secret" {
		t.Fatalf("device login did not persist the organization grant: %v", err)
	}
}

func TestPreparationRejectsUnsafeIssuerAndFlags(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer srv.Close()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvOIDCClientID, "test-client")
	t.Setenv(config.EnvOIDCIssuer, "http://example.com")
	c := &loginCommander{openBrowser: func(string) error {
		t.Fatal("opened the browser with invalid settings")
		return nil
	}}
	if _, err := runLogin(t, c); err == nil || !strings.Contains(err.Error(), "not a valid sign-in issuer URL") {
		t.Fatalf("login = %v, want unsafe issuer error", err)
	}
	t.Setenv(config.EnvOIDCIssuer, srv.URL)
	if _, err := runLogin(t, c, "--device", "--callback-port", "8000"); err == nil || !strings.Contains(err.Error(), "cannot be used with --device") {
		t.Fatalf("login = %v, want invalid flag error", err)
	}
	if _, err := runLogin(t, c, "--api-url", "http://example.com"); err == nil || !strings.Contains(err.Error(), "not a valid API URL") {
		t.Fatalf("login = %v, want unsafe API URL error", err)
	}
	if _, err := runLogin(t, c, "--personal", "--orgs"); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Fatalf("login = %v, want conflicting modes error", err)
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("sent %d requests before validation", n)
	}
}

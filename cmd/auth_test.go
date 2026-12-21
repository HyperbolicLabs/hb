package cmd_test

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"

	"github.com/HyperbolicLabs/hb/cmd"
	"github.com/HyperbolicLabs/hb/internal/config"
)

type noAuthInput struct{ t *testing.T }

func (r noAuthInput) Read([]byte) (int, error) {
	r.t.Error("command read stdin")
	return 0, io.EOF
}

func runAuth(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	root := cmd.NewRootCmd()
	root.SetArgs(args)
	root.SetIn(noAuthInput{t})
	var out, diagnostics bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&diagnostics)
	root.SilenceErrors = true
	err := root.ExecuteContext(t.Context())
	return out.String(), diagnostics.String(), err
}

func TestSavedSignInRefreshPrecedenceAndLogout(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "")
	// Changes to current settings must not repoint already-issued credentials.
	t.Setenv(config.EnvOIDCIssuer, "http://unrelated.example")
	t.Setenv(config.EnvOIDCClientID, "other-client")
	var refreshes, revocations atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_, _ = fmt.Fprintf(w, `{"issuer":%[1]q,"authorization_endpoint":"%[1]s/authorize","token_endpoint":"%[1]s/token","revocation_endpoint":"%[1]s/revoke"}`, base)
		case "/token":
			refreshes.Add(1)
			if r.Method != http.MethodPost || r.ParseForm() != nil || r.PostForm.Get("client_id") != "saved-client" || r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") != "old-refresh" {
				t.Error("wrong refresh request")
			}
			_, _ = io.WriteString(w, `{"access_token":"fresh-access","refresh_token":"rotated-refresh","expires_in":600}`)
		case "/revoke":
			revocations.Add(1)
			if r.Method != http.MethodPost || r.ParseForm() != nil || r.PostForm.Get("client_id") != "saved-client" || r.PostForm.Get("token") != "rotated-refresh" || r.PostForm.Get("token_type_hint") != "refresh_token" {
				t.Error("wrong revocation request")
			}
			w.WriteHeader(http.StatusOK) // RFC 7009 allows an empty body.
		default:
			t.Errorf("unexpected issuer request to %s", r.URL.Path)
		}
	}))
	defer issuer.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/users/me" {
			t.Errorf("unexpected API request to %s", r.URL.Path)
		}
		_, _ = fmt.Fprintf(w, `{"id":"test-user","name":%q}`, r.Header.Get("Authorization"))
	}))
	defer api.Close()
	t.Setenv(config.EnvAPIURL, api.URL)
	s := &config.Session{Email: "person@example.com", ExpiresAt: time.Now().Add(-time.Minute).Unix(), AccessToken: "old-access", RefreshToken: "old-refresh", ClientID: "saved-client", Issuer: issuer.URL, APIURL: api.URL}
	if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
	if out, _, err := runAuth(t, "account", "key"); err != nil || !strings.Contains(out, "person@example.com") || strings.Contains(out, "old-") {
		t.Fatalf("hb account key = %q, %v", out, err)
	}
	if err := config.SaveKey("saved-key"); err != nil {
		t.Fatal(err)
	}
	whoami := func(want string) {
		t.Helper()
		out, diagnostics, err := runAuth(t, "account", "whoami", "--api-url", api.URL)
		if err != nil || diagnostics != "" || !strings.Contains(out, "Bearer "+want) {
			t.Fatalf("hb account whoami = %q, %q, %v; want %q", out, diagnostics, err, want)
		}
	}
	t.Setenv(config.EnvAPIKey, "env-key")
	whoami("env-key")
	t.Setenv(config.EnvAPIKey, "")
	whoami("saved-key")
	if n := refreshes.Load(); n != 0 {
		t.Fatalf("refreshed despite active API key (%d requests)", n)
	}
	if _, err := config.RemoveKey(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		whoami("fresh-access")
	}
	if n := refreshes.Load(); n != 1 {
		t.Errorf("refresh requests = %d, want one", n)
	}
	if err := config.SaveKey("keep-this-key"); err != nil {
		t.Fatal(err)
	}
	if out, diagnostics, err := runAuth(t, "logout"); err != nil || diagnostics != "" || !strings.Contains(out, "Signed out") || !strings.Contains(out, "saved API key is still active") || strings.Contains(out, "keep-this-key") {
		t.Fatalf("hb logout = %q, %q, %v", out, diagnostics, err)
	}
	if n := revocations.Load(); n != 1 {
		t.Errorf("revocation requests = %d, want one", n)
	}
	if s, err := config.LoadSession(); s != nil || err != nil {
		t.Errorf("logout left a saved sign-in (error %v)", err)
	}
	whoami("keep-this-key")
}

func TestComputeUsesSavedSignIn(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "")
	for _, tc := range []struct{ command, path, response string }{
		{"discover", hyperbolictest.PathRentalOptions, `[]`},
		{"ls", hyperbolictest.PathActiveRentals, `{"totalPages":1,"items":[]}`},
	} {
		t.Run(tc.command, func(t *testing.T) {
			var requests atomic.Int32
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.Header.Get("Authorization") != "Bearer test-access" {
					t.Error("unexpected request or missing saved sign-in credential")
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				_, _ = io.WriteString(w, tc.response)
			}))
			defer api.Close()
			s := &config.Session{AccessToken: "test-access", ExpiresAt: time.Now().Add(time.Hour).Unix(), APIURL: api.URL}
			if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
				t.Fatal(err)
			}
			out, diagnostics, err := runAuth(t, "compute", tc.command, "--api-url", api.URL, "--json")
			if err != nil || strings.TrimSpace(out) != "[]" || diagnostics != "" || requests.Load() != 1 {
				t.Fatalf("hb compute %s = %q, %q, %v (requests: %d)", tc.command, out, diagnostics, err, requests.Load())
			}
		})
	}
}

func TestUnsafeAPIURLDoesNotRefreshSavedSignIn(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "")
	var requests atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer issuer.Close()
	s := &config.Session{RefreshToken: "refresh-token", ClientID: "client", Issuer: issuer.URL}
	if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"account", "whoami"}, {"compute", "discover"}, {"compute", "ls"}} {
		_, _, err := runAuth(t, append(args, "--api-url", "http://example.com")...)
		if err == nil || !strings.Contains(err.Error(), "not a valid API URL") {
			t.Errorf("%v = %v, want invalid API URL error", args, err)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("issuer received %d requests, want none", n)
	}
}

func TestLogoutRemovesSessionWithUnsafeIssuer(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := &config.Session{RefreshToken: "refresh-token", ClientID: "client", Issuer: "http://unrelated.example"}
	if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
	if out, diagnostics, err := runAuth(t, "logout"); err != nil || !strings.Contains(out, "Signed out") || !strings.Contains(diagnostics, "URL must use HTTPS") || strings.Contains(diagnostics, "refresh-token") {
		t.Fatalf("hb logout = %q, %q, %v", out, diagnostics, err)
	}
	if s, err := config.LoadSession(); s != nil || err != nil {
		t.Errorf("logout left a saved sign-in (error %v)", err)
	}
}

package session

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/oidc"
)

func TestConcurrentRefreshUsesRotatingTokenOnce(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_, _ = fmt.Fprintf(w, `{"issuer":%[1]q,"authorization_endpoint":"%[1]s/authorize","token_endpoint":"%[1]s/token"}`, base)
		case "/token":
			if requests.Add(1) != 1 || r.ParseForm() != nil || r.PostForm.Get("refresh_token") != "old-refresh" {
				t.Error("unexpected refresh request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	s := &config.Session{RefreshToken: "old-refresh", Issuer: srv.URL, ClientID: "client"}
	if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
	saved, err := config.LoadSession()
	if err != nil {
		t.Fatal(err)
	}
	var users sync.WaitGroup
	start := make(chan struct{})
	for range 8 {
		users.Go(func() {
			<-start
			if token, err := Token(t.Context(), saved.LoginID); err != nil || token != "new-access" {
				t.Errorf("Token() = %q, %v", token, err)
			}
		})
	}
	close(start)
	users.Wait()
	if n := requests.Load(); n != 1 {
		t.Errorf("refresh requests = %d, want one", n)
	}
	if s, err := config.LoadSession(); err != nil || s == nil || s.RefreshToken != "new-refresh" || s.LoginID != saved.LoginID {
		t.Errorf("rotated token or original login ID was not persisted (error %v)", err)
	}
}

func TestCancellationDuringRotationSavesTokens(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			cancel() // The issuer consumed the old token before we got the response.
			_, _ = io.WriteString(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"issuer":"http://%[1]s","authorization_endpoint":"http://%[1]s/authorize","token_endpoint":"http://%[1]s/token"}`, r.Host)
	}))
	defer srv.Close()
	s := &config.Session{LoginID: "login", RefreshToken: "old", Issuer: srv.URL, ClientID: "client"}
	if err := config.UpdateSession(ctx, func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := Token(ctx, s.LoginID); !errors.Is(err, context.Canceled) {
		t.Fatalf("Token should not let the original request proceed: %v", err)
	}
	if saved, err := config.LoadSession(); err != nil || saved == nil || saved.RefreshToken != "new-refresh" || saved.AccessToken != "new-access" {
		t.Fatalf("rotated tokens not saved: %v", err)
	}
}

func TestNewLoginReplacesIdentityAndUsesIDTokenOrg(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	save := func(s *config.Session) {
		t.Helper()
		if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
			t.Fatal(err)
		}
	}
	tokens := oidc.Tokens{AccessToken: "oat_opaque", RefreshToken: "refresh", ExpiresIn: 3600}
	tokens.IDToken = "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user","email":"a@example.org","org_id":"org_a"}`)) + ".sig"
	first, err := FromTokens("https://issuer.example", "client", tokens)
	if err != nil || first.OrgID != "org_a" {
		t.Fatalf("missing ID token organization: %v", err)
	}
	first.Orgs = []config.OrgGrant{{ID: "org_a"}}
	save(first)
	tokens.IDToken = "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user"}`)) + ".sig"
	second, err := FromTokens(first.Issuer, first.ClientID, tokens)
	if err != nil {
		t.Fatal(err)
	}
	save(second)
	if _, err := Token(t.Context(), first.LoginID); !errors.Is(err, ErrLoginChanged) {
		t.Fatalf("old command accepted replacement sign-in: %v", err)
	}
	s, err := config.LoadSession()
	if err != nil || s == nil || s.Subject != "user" || s.OrgID != "" || s.Email != "" || len(s.Orgs) != 0 {
		t.Fatalf("replacement login retained stale identity: %v", err)
	}
}

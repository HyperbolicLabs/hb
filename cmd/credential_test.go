package cmd_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/session"
)

func saveExpiredLogin(t *testing.T, issuer string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "")
	s := &config.Session{LoginID: "original", RefreshToken: "old-refresh", Issuer: issuer, ClientID: "client"}
	if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
}

func rejectingIssuer(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "hyperbolic-cli" {
			t.Errorf("issuer user agent = %q", r.UserAgent())
		}
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_, _ = fmt.Fprintf(w, `{"issuer":"http://%[1]s","authorization_endpoint":"http://%[1]s/authorize","token_endpoint":"http://%[1]s/token"}`, r.Host)
		case "/token":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprint(w, `{"error":"invalid_grant"}`)
		default:
			t.Errorf("unexpected issuer request: %s", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestRevokedSessionStopsBeforeMutationOrPolling(t *testing.T) {
	var requests atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer api.Close()
	for _, args := range [][]string{
		{"volume", "create", "--yes", "--region", "us-central-1", "--size-gb", "256"},
		{"compute", "wait", "r_live", "--timeout", "1s"},
	} {
		saveExpiredLogin(t, rejectingIssuer(t))
		out, diagnostics, err := runAuth(t, append(args, "--api-url", api.URL)...)
		if !errors.Is(err, session.ErrLoginRequired) || hyperbolic.IsOutcomeUnknown(err) || strings.Contains(diagnostics, "retrying") || out != "" {
			t.Fatalf("%v = %q, %q, %v; want login required", args, out, diagnostics, err)
		}
		if saved, err := config.LoadSession(); err != nil || saved != nil {
			t.Fatalf("revoked grant not removed: %v", err)
		}
	}
	if requests.Load() != 0 {
		t.Fatalf("sent %d API requests before obtaining credentials", requests.Load())
	}
}

func TestIssuerOutageIsNotAnAPIOutage(t *testing.T) {
	issuer := httptest.NewServer(http.NotFoundHandler())
	issuer.Close()
	saveExpiredLogin(t, issuer.URL)
	api := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected API call") }))
	defer api.Close()
	_, _, err := runAuth(t, "account", "whoami", "--api-url", api.URL)
	if _, _, ok := client.Unreachable(err); ok || !errors.Is(err, session.ErrRefresh) {
		t.Fatalf("expected an issuer error, not an API outage: %v", err)
	}
	public := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected credential on anonymous request")
		}
		_, _ = fmt.Fprint(w, `[]`)
	}))
	defer public.Close()
	out, diagnostic, err := runAuth(t, "compute", "discover", "--json", "--api-url", public.URL)
	if err != nil || strings.TrimSpace(out) != "[]" || !strings.Contains(diagnostic, "public availability") {
		t.Fatalf("public discovery during outage: %q, %q, %v", out, diagnostic, err)
	}
	if saved, err := config.LoadSession(); err != nil || saved == nil {
		t.Fatalf("issuer outage lost the saved session: %v", err)
	}
}

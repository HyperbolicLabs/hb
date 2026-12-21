package cmd_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"

	"github.com/HyperbolicLabs/hb/internal/config"
)

func persistContexts(t *testing.T, apiURL string, grants ...*config.Session) {
	t.Helper()
	if err := config.UpdateAccounts(t.Context(), apiURL, func(a *config.Accounts, _ **config.Session) (bool, error) {
		a.Active, a.UserID = grants[0].Account.ID(), "user_123"
		for _, g := range grants {
			g.UserID, g.APIURL = a.UserID, apiURL
			a.Grants[g.Account.ID()] = g
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func fixtureGrant(token string, account config.Account) *config.Session {
	return &config.Session{LoginID: token, AccessToken: token, ExpiresAt: time.Now().Add(time.Hour).Unix(), Account: account, Verified: true}
}

var testPersonal = config.Account{Kind: "personal"}

func fixtureOrg(id, slug, name string) config.Account {
	return config.Account{Kind: "organization", Organization: &config.Organization{ID: id, Slug: slug, Name: name}}
}

func writeProfile(w http.ResponseWriter, a config.Account) {
	_ = json.NewEncoder(w).Encode(map[string]any{"id": "user_123", "name": "Alex", "accountContext": a})
}

func TestContextSwitchAndPerCommandOverride(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "")
	acme, research := fixtureOrg("org_acme", "acme", "Acme"), fixtureOrg("org_research", "research", "Research")
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var account config.Account
		var credit int
		switch r.Header.Get("Authorization") {
		case "Bearer personal-token":
			account, credit = testPersonal, 100
		case "Bearer acme-token":
			account, credit = acme, 200
		case "Bearer research-token", "Bearer overriding-key":
			account, credit = research, 300
		default:
			t.Error("missing the selected credential")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v2/users/me":
			writeProfile(w, account)
		case hyperbolictest.PathBalance:
			_, _ = fmt.Fprintf(w, `{"balanceCents":%d,"maxOverdraftCents":0}`, credit)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer api.Close()
	t.Setenv(config.EnvAPIURL, api.URL)
	persistContexts(t, api.URL, fixtureGrant("personal-token", testPersonal), fixtureGrant("acme-token", acme), fixtureGrant("research-token", research))

	check := func(want string, args ...string) {
		t.Helper()
		out, errw, err := runAuth(t, args...)
		if err != nil || errw != "" || !strings.Contains(out, want) || strings.Contains(out, "-token") {
			t.Fatalf("%v: %q %q %v; want %q", args, out, errw, err, want)
		}
	}
	check("Account: Personal", "account", "context")
	check(`"id": "org_research"`, "account", "context", "list", "--json")
	check("Now using Acme", "account", "context", "use", "acme")
	check("Balance: 2.00 USD", "account", "balance")
	check("Balance: 1.00 USD", "account", "balance", "--context", "personal")
	check("Account: Acme", "account", "whoami")
	check("Now using Research", "account", "context", "use", "org_research")
	check("Account: Research", "account", "whoami")
	check("Now using Personal", "account", "context", "use", "personal")
	check("Account: Personal", "account", "whoami")

	t.Setenv(config.EnvAPIKey, "overriding-key")
	check("Account: Research", "account", "whoami")
	for _, args := range [][]string{{"account", "context", "use", "acme"}, {"account", "balance", "--context", "acme"}} {
		if _, _, err := runAuth(t, args...); err == nil || !strings.Contains(err.Error(), "HYPERBOLIC_API_KEY is active") {
			t.Fatalf("%v ignored the key override: %v", args, err)
		}
	}
}

func TestLogoutClearsOnlyThisAPIsContextsAndKeepsTheKey(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "")
	apiURL := "https://api.hyperbolic.ai"
	other := "https://staging.example.test"
	persistContexts(t, apiURL, fixtureGrant("personal-token", testPersonal), fixtureGrant("work-token", fixtureOrg("org_work", "work", "Work")))
	persistContexts(t, other, fixtureGrant("staging-token", testPersonal))
	if err := config.SaveKey("existing-key"); err != nil {
		t.Fatal(err)
	}
	out, diagnostics, err := runAuth(t, "logout", "--api-url", apiURL)
	if err != nil || diagnostics != "" || !strings.Contains(out, "saved API key is still active") {
		t.Fatalf("logout = %q, %q, %v", out, diagnostics, err)
	}
	a, err := config.LoadAccounts(apiURL)
	if err != nil || len(a.Grants) != 0 || a.Active != "" {
		t.Fatalf("logout did not clear this API: %v", err)
	}
	a, err = config.LoadAccounts(other)
	if err != nil || a.Active != "personal" || a.Grants["personal"] == nil {
		t.Fatalf("logout lost another API's sign-in: %v", err)
	}
	if key, _, err := config.APIKey(); err != nil || key != "existing-key" {
		t.Fatalf("logout lost the API key: %v", err)
	}
}

func TestContextUseMigratesVerifiedLegacySession(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "")
	acme := fixtureOrg("org_acme", "acme", "Acme")
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/users/me" || r.Header.Get("Authorization") != "Bearer legacy-token" {
			t.Error("did not verify the old token itself")
		}
		writeProfile(w, acme)
	}))
	defer api.Close()
	g := &config.Session{LoginID: "legacy", APIURL: api.URL, AccessToken: "legacy-token", ExpiresAt: time.Now().Add(time.Hour).Unix(), OrgID: "org_stale_hint"}
	if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return g, nil }); err != nil {
		t.Fatal(err)
	}
	out, _, err := runAuth(t, "account", "context", "use", "acme", "--api-url", api.URL)
	if err != nil || !strings.Contains(out, "Now using Acme") {
		t.Fatalf("context use: %q, %v", out, err)
	}
	a, err := config.LoadAccounts(api.URL)
	if err != nil || a.Active != "org_acme" || a.Grants["org_acme"] == nil {
		t.Fatalf("did not import the verified legacy account: %v", err)
	}
	if old, err := config.LoadSession(); err != nil || old != nil {
		t.Fatalf("retained a duplicate legacy credential: %v", err)
	}
}

func TestContextNeverSendsCredentialToAnotherAPI(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "")
	persistContexts(t, "https://api.hyperbolic.ai", fixtureGrant("personal-token", testPersonal))
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected request to another API") }))
	defer srv.Close()
	for _, args := range [][]string{
		{"account", "whoami", "--context", "personal"},
		{"account", "context", "use", "personal"},
	} {
		if _, _, err := runAuth(t, append(args, "--api-url", srv.URL)...); err == nil {
			t.Fatalf("%v unexpectedly succeeded", args)
		}
	}
}

func TestContextRejectsRefreshForDifferentAccount(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "")
	var exchanges, checks atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_, _ = fmt.Fprintf(w, `{"issuer":"http://%[1]s","authorization_endpoint":"http://%[1]s/authorize","token_endpoint":"http://%[1]s/token"}`, r.Host)
		case "/token":
			exchanges.Add(1)
			_, _ = io.WriteString(w, `{"access_token":"wrong-account","refresh_token":"rotated","expires_in":3600}`)
		default:
			t.Errorf("unexpected issuer call %s", r.URL.Path)
		}
	}))
	defer issuer.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v2/users/me" || r.Header.Get("Authorization") != "Bearer wrong-account" {
			t.Errorf("sent a billable request without verifying account or fell back: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		checks.Add(1)
		writeProfile(w, testPersonal)
	}))
	defer api.Close()
	acme := fixtureGrant("old-acme-token", fixtureOrg("org_acme", "acme", "Acme"))
	acme.Issuer, acme.ClientID, acme.RefreshToken, acme.ExpiresAt = issuer.URL, "test-client", "original", 1
	persistContexts(t, api.URL, acme, fixtureGrant("personal-token", testPersonal))
	for range 2 {
		_, _, err := runAuth(t, "volume", "create", "--yes", "--region", "us-central-1", "--size-gb", "256", "--api-url", api.URL)
		if err == nil || !strings.Contains(err.Error(), "no longer matches its verified account") {
			t.Fatalf("volume create = %v", err)
		}
	}
	a, err := config.LoadAccounts(api.URL)
	g := a.Grants["org_acme"]
	if err != nil || a.Active != "org_acme" || g == nil || g.RefreshToken != "rotated" || g.Verified || exchanges.Load() != 1 || checks.Load() != 2 {
		t.Fatalf("rotated credential should persist unverified: exchanges=%d checks=%d err=%v", exchanges.Load(), checks.Load(), err)
	}
}

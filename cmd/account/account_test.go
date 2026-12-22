package account_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"

	"github.com/HyperbolicLabs/hb/cmd/account"
	"github.com/HyperbolicLabs/hb/internal/config"
)

type unreadableInput struct{ t *testing.T }

func (r unreadableInput) Read([]byte) (int, error) {
	r.t.Error("account command read stdin")
	return 0, io.EOF
}

func runAccount(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := account.NewAccountCmd()
	cmd.SetArgs(args)
	cmd.SetIn(unreadableInput{t})
	var out, diagnostics bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&diagnostics)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	err = cmd.Execute()
	return out.String(), diagnostics.String(), err
}

func setAccountEnv(t *testing.T, key string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, key)
	t.Setenv(config.EnvAPIURL, "")
}

func newAccountFixture(t *testing.T, path, response string) (url string, requests *atomic.Int32) {
	t.Helper()
	setAccountEnv(t, hyperbolictest.DefaultAPIKey)
	requests = new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != path {
			t.Errorf("request = %s %s; want GET %s", r.Method, r.URL.Path, path)
		}
		if r.Header.Get("Authorization") != "Bearer "+hyperbolictest.DefaultAPIKey {
			t.Error("request lacked the configured API key")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, requests
}

func accountOutput(t *testing.T, args ...string) string {
	t.Helper()
	out, stderr, err := runAccount(t, args...)
	if err != nil || stderr != "" {
		t.Fatalf("account %v: error = %v, stderr = %q", args, err, stderr)
	}
	return out
}

func TestWhoami(t *testing.T) {
	url, requests := newAccountFixture(t, "/v2/users/me", `{
		"id":"user_123","name":"Test User","email":"user@example.com","role":"pro",
		"accountContext":{"kind":"organization","organization":{"id":"org_acme","slug":"acme","name":"Acme"}}
	}`)
	out := accountOutput(t, "whoami", "--api-url", url)
	if out != "User: Test User <user@example.com>\nUser ID: user_123\nRole: pro\nAccount: Acme (acme, org_acme)\n" {
		t.Errorf("text output = %q", out)
	}
	out = accountOutput(t, "whoami", "--api-url", url, "--json")
	var user hyperbolic.CurrentUser
	if err := json.Unmarshal([]byte(out), &user); err != nil {
		t.Fatalf("invalid JSON output %q: %v", out, err)
	}
	if !strings.Contains(out, `"accountContext"`) || !strings.Contains(out, `"org_acme"`) {
		t.Errorf("missing context in JSON: %s", out)
	}
	if user.ID != "user_123" || user.Email != "user@example.com" || user.Name.GetOrEmpty() != "Test User" || user.Role != "pro" {
		t.Errorf("unexpected user output: %s", out)
	}
	if n := requests.Load(); n != 2 {
		t.Errorf("requests = %d; want one per execution", n)
	}
}

func TestBalance(t *testing.T) {
	srv := hyperbolictest.NewServer(t)
	srv.SetBalance(-1234, 5678)
	setAccountEnv(t, srv.APIKey)
	out := accountOutput(t, "balance", "--api-url", srv.URL)
	if out != "Balance: -12.34 USD\nMaximum overdraft: 56.78 USD\n" {
		t.Errorf("text output = %q", out)
	}
	out = accountOutput(t, "balance", "--api-url", srv.URL, "--json")
	var balance hyperbolic.AccountBalance
	if err := json.Unmarshal([]byte(out), &balance); err != nil {
		t.Fatalf("invalid JSON output %q: %v", out, err)
	}
	if balance.BalanceCents != -1234 || balance.MaxOverdraftCents != 5678 {
		t.Errorf("unexpected balance in cents: %s", out)
	}
	if n := srv.Requests(http.MethodGet, hyperbolictest.PathBalance); n != 2 {
		t.Errorf("requests = %d; want one per execution", n)
	}
}

func TestAPIKeysMetadataOnly(t *testing.T) {
	url, requests := newAccountFixture(t, "/v2/api-keys/list", `[
		{"publicId":"key_active","last4":"abcd","createdAt":"2026-06-01T12:00:00Z",
		 "revokedAt":null,"orgId":null,"userId":"user_123","secret":"must-not-print-this-secret"},
		{"publicId":"key_revoked","last4":"wxyz","createdAt":"2026-06-01T13:00:00Z",
		 "revokedAt":"2026-06-02T15:00:00Z","orgId":null,"userId":"user_123","key":"must-not-print-this-key"}
	]`)
	text := accountOutput(t, "api-keys", "--api-url", url)
	for _, s := range []string{"key_active", "...abcd", "2026-06-01T12:00:00Z", "key_revoked", "...wxyz", "2026-06-02T15:00:00Z"} {
		if !strings.Contains(text, s) {
			t.Errorf("text output %q does not contain %q", text, s)
		}
	}
	out := accountOutput(t, "api-keys", "--api-url", url, "--json")
	var keys []hyperbolic.APIKey
	if err := json.Unmarshal([]byte(out), &keys); err != nil {
		t.Fatalf("invalid JSON output %q: %v", out, err)
	}
	if len(keys) != 2 || keys[0].PublicID != "key_active" || keys[0].Last4 != "abcd" || !keys[0].RevokedAt.IsNull() ||
		keys[1].PublicID != "key_revoked" || keys[1].Last4 != "wxyz" || keys[1].RevokedAt.GetOrEmpty().IsZero() {
		t.Errorf("unexpected key metadata: %s", out)
	}
	for _, output := range []string{text, out} {
		if strings.Contains(output, "must-not-print") || strings.Contains(output, hyperbolictest.DefaultAPIKey) {
			t.Error("API key listing leaked a secret")
		}
	}
	if n := requests.Load(); n != 2 {
		t.Errorf("requests = %d; want one per execution", n)
	}
}

func TestAPIKeysEmpty(t *testing.T) {
	url, _ := newAccountFixture(t, "/v2/api-keys/list", `[]`)
	if out := accountOutput(t, "api-keys", "--api-url", url); out != "No API keys found.\n" {
		t.Errorf("text output = %q", out)
	}
	if out := accountOutput(t, "api-keys", "--api-url", url, "--json"); strings.TrimSpace(out) != "[]" {
		t.Errorf("JSON output = %q; want an empty array", out)
	}
}

func TestPreparationRejectsUnsafeURLWithoutFetching(t *testing.T) {
	url, requests := newAccountFixture(t, "", "")
	t.Setenv(config.EnvAPIURL, url)
	for _, subcommand := range []string{"whoami", "balance", "api-keys"} {
		t.Run(subcommand, func(t *testing.T) {
			out, _, err := runAccount(t, subcommand, "--api-url", "http://remote.example.com", "--json")
			if err == nil || !strings.Contains(err.Error(), "not a valid API URL") || !strings.Contains(err.Error(), "refusing plaintext") {
				t.Fatalf("error = %v; want unsafe URL rejection in preparation", err)
			}
			if out != "" || requests.Load() != 0 {
				t.Errorf("unsafe URL produced output %q or requests (%d)", out, requests.Load())
			}
		})
	}
}

func TestLocalKey(t *testing.T) {
	url, requests := newAccountFixture(t, "", "")
	t.Setenv(config.EnvAPIURL, url)
	t.Setenv(config.EnvAPIKey, "sk-local-1234")
	if out := accountOutput(t, "key"); !strings.Contains(out, "...1234 from HYPERBOLIC_API_KEY") || strings.Contains(out, "sk-local") {
		t.Errorf("key = %q", out)
	}
	_, _, err := runAccount(t, "key", "set", "--api-url", "http://remote.example.com")
	if err == nil || !strings.Contains(err.Error(), "refusing plaintext") {
		t.Fatalf("key set error = %v; want unsafe URL rejection before reading stdin", err)
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("requests = %d; want none", n)
	}
}

func TestPreparationRequiresKeyAndValidOutput(t *testing.T) {
	url, requests := newAccountFixture(t, "", "")
	t.Setenv(config.EnvAPIKey, "")
	for _, subcommand := range []string{"whoami", "balance", "api-keys"} {
		t.Run(subcommand, func(t *testing.T) {
			out, _, err := runAccount(t, subcommand, "--api-url", url, "--output", "ndjson")
			if err == nil || !strings.Contains(err.Error(), "unknown output format") || out != "" {
				t.Errorf("invalid output format: error = %v, stdout = %q", err, out)
			}
			out, _, err = runAccount(t, subcommand, "--api-url", url)
			if err == nil || !strings.Contains(err.Error(), "hb account key set") || !strings.Contains(err.Error(), "HYPERBOLIC_API_KEY") || out != "" {
				t.Errorf("missing credential: error = %v, stdout = %q", err, out)
			}
			if n := requests.Load(); n != 0 {
				t.Errorf("requests = %d; want none", n)
			}
		})
	}
}

func TestAccountUnauthorized(t *testing.T) {
	srv := hyperbolictest.NewServer(t)
	setAccountEnv(t, "incorrect-fixture-key")
	out, _, err := runAccount(t, "balance", "--api-url", srv.URL, "--json")
	if !hyperbolic.IsUnauthorized(err) || !strings.Contains(err.Error(), "API rejected the credential (HTTP 401)") {
		t.Errorf("error = %v; want wrapped unauthorized error and a credential hint", err)
	}
	if out != "" {
		t.Errorf("stdout on API error = %q; want none", out)
	}
	if n := srv.Requests(http.MethodGet, hyperbolictest.PathBalance); n != 1 {
		t.Errorf("requests = %d; want one", n)
	}
}

package key

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/HyperbolicLabs/hb/internal/config"
)

// setup isolates the config file and environment, and serves status for every request.
func setup(t *testing.T, status int) (url string, requests *atomic.Int32) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "")
	t.Setenv("HYPERBOLIC_API_URL", "")

	requests = new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/v2/users/me" || r.Header.Get("Authorization") != "Bearer sk-secret-1234" {
			t.Errorf("unexpected request: %s %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, requests
}

func run(stdin string, args ...string) (string, error) {
	var out bytes.Buffer
	cmd := NewKeyCmd()
	cmd.SetArgs(append([]string{}, args...))
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	err := cmd.Execute()
	return out.String(), err
}

func TestSet(t *testing.T) {
	url, requests := setup(t, http.StatusOK)

	out, err := run("  sk-secret-1234\n", "set", "--api-url", url)
	if err != nil {
		t.Fatalf("set = %v", err)
	}
	if !strings.Contains(out, "Saved the API key ending ...1234") || strings.Contains(out, "sk-secret") {
		t.Errorf("output = %q", out)
	}
	if requests.Load() != 1 {
		t.Errorf("checked the key %d times, want 1", requests.Load())
	}
	if key, _ := config.LoadKey(); key != "sk-secret-1234" {
		t.Errorf("saved key = %q", key)
	}
}

func TestSetDoesNotSaveAKeyItCouldNotVerify(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		stdin  string
		want   string
	}{
		{"rejected", http.StatusUnauthorized, "sk-secret-1234", "rejected that API key (HTTP 401), so it was not saved"},
		{"API down", http.StatusBadGateway, "sk-secret-1234", "could not check the key, so it was not saved"},
		{"empty", http.StatusOK, "  \n", "no API key was entered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			url, _ := setup(t, tc.status)
			_, err := run(tc.stdin, "set", "--api-url", url)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to contain %q", err, tc.want)
			}
			if key, _ := config.LoadKey(); key != "" {
				t.Errorf("saved key = %q, want none", key)
			}
		})
	}
}

func TestSetSkipCheck(t *testing.T) {
	url, requests := setup(t, http.StatusUnauthorized)
	t.Setenv(config.EnvAPIKey, "from-env")

	out, err := run("sk-secret-1234", "set", "--api-url", url, "--skip-check")
	if err != nil {
		t.Fatalf("set = %v", err)
	}
	if requests.Load() != 0 {
		t.Error("called the API despite --skip-check")
	}
	if !strings.Contains(out, "takes priority over the saved key") {
		t.Errorf("output = %q, want a warning about HYPERBOLIC_API_KEY", out)
	}
}

func TestShowAndRemove(t *testing.T) {
	setup(t, http.StatusOK)
	path, _ := config.Path()

	steps := []struct {
		name string
		do   func()
		args []string
		want string
	}{
		{"no key", nil, nil, "No API key is set."},
		{"nothing to remove", nil, []string{"remove"}, "No saved API key to remove."},
		{"saved key", func() { _ = config.SaveKey("sk-saved-5678") }, nil, "ending ...5678 saved in " + path},
		{"environment wins", func() { t.Setenv(config.EnvAPIKey, "sk-env-9999") }, nil, "ending ...9999 from HYPERBOLIC_API_KEY"},
		{"remove", nil, []string{"remove"}, "Removed the saved API key from " + path + ".\nHYPERBOLIC_API_KEY is still set"},
	}
	for _, step := range steps {
		if step.do != nil {
			step.do()
		}
		out, err := run("", step.args...)
		if err != nil || !strings.Contains(out, step.want) {
			t.Errorf("%s: output = %q, %v; want it to contain %q", step.name, out, err, step.want)
		}
	}
}

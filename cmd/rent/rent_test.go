package rent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/config"
)

const testKey = "rental-test-key"

func rentalEnv(t *testing.T, key string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, key)
	t.Setenv(config.EnvAPIURL, "")
}

func rentalServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	rentalEnv(t, testKey)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+testKey {
			t.Errorf("Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

type noRead struct{ t *testing.T }

func (r noRead) Read(_ []byte) (int, error) {
	r.t.Fatal("unexpected stdin read")
	return 0, nil
}

type result struct {
	stdout, stderr string
	err            error
}

func run(t *testing.T, ctx context.Context, cmd *naja.Command, apiURL string, args ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd.SetIn(noRead{t})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SilenceUsage = true
	cmd.SetArgs(append(args, "--api-url", apiURL))
	err := cmd.ExecuteContext(ctx)
	return result{stdout.String(), stderr.String(), err}
}

func mustJSON[T any](t *testing.T, got result) T {
	t.Helper()
	var out T
	if got.err != nil {
		t.Fatalf("execute: %v (%s)", got.err, got.stderr)
	}
	if err := json.Unmarshal([]byte(got.stdout), &out); err != nil {
		t.Fatalf("decode stdout %q: %v", got.stdout, err)
	}
	return out
}

func expectError(t *testing.T, got result, want string) {
	t.Helper()
	if got.err == nil || !strings.Contains(got.err.Error(), want) || got.stdout != "" {
		t.Fatalf("result = %+v, want no stdout and error containing %q", got, want)
	}
}

func readBody[T any](t *testing.T, r *http.Request) T {
	t.Helper()
	var value T
	if err := json.NewDecoder(r.Body).Decode(&value); err != nil {
		t.Errorf("decode request: %v", err)
	}
	return value
}

func respond(w http.ResponseWriter, body string) { _, _ = fmt.Fprintln(w, body) }

func TestRentGroupsOnlyShowHelp(t *testing.T) {
	rentalEnv(t, "")
	for _, args := range [][]string{{}, {"reservation"}} {
		var out bytes.Buffer
		cmd := NewRentCmd()
		cmd.SetArgs(append([]string{}, args...))
		cmd.SetIn(noRead{t})
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		if err := cmd.Execute(); err != nil || !strings.Contains(out.String(), "Available Commands") {
			t.Fatalf("rent %v: %v, output %q", args, err, out.String())
		}
	}
}

func TestPreparationRejectsUnsafeURLWithoutFetching(t *testing.T) {
	var requests atomic.Int32
	srv := rentalServer(t, func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})
	t.Setenv(config.EnvAPIURL, srv.URL)
	for _, args := range [][]string{
		{"options"}, {"watch", "--once"}, {"list"}, {"history"}, {"show", "r1"}, {"summary"},
		{"create", "--gpu", "h100", "--count", "1", "--region", "us-central-1", "--yes"},
		{"wait", "r1"}, {"ssh", "r1"}, {"terminate", "r1", "--yes"},
		{"update", "r1", "--label", "job"}, {"reboot", "r1", "--instance", "i1", "--yes"}, {"monitoring", "r1", "--collection", "off"},
		{"reservation", "options"}, {"reservation", "request", "--count", "8", "--yes"},
		{"reservation", "convert", "r1", "--days", "7", "--quote"},
		{"reservation", "convert", "r1", "--days", "7", "--yes", "--expected-total-price-cents", "300"},
		{"reservation", "extend", "r1", "--days", "7", "--quote"},
		{"reservation", "extend", "r1", "--days", "7", "--yes", "--expected-total-price-cents", "300", "--current-reserved-until", "2027-01-01T00:00:00Z"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			expectError(t, run(t, t.Context(), NewRentCmd(), "http://remote.example.com", args...), "refusing plaintext")
		})
	}
	if requests.Load() != 0 {
		t.Fatalf("unsafe URL used configured fallback; requests = %d", requests.Load())
	}
}

func TestRentalReadRequiresAKeyBeforeFetching(t *testing.T) {
	srv := rentalServer(t, func(_ http.ResponseWriter, _ *http.Request) { t.Error("unexpected API request") })
	t.Setenv(config.EnvAPIKey, "")
	expectError(t, run(t, t.Context(), NewShowCmd(), srv.URL, "r1"), "no API key")
}

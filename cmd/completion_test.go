package cmd_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"

	"github.com/HyperbolicLabs/hb/cmd"
	"github.com/HyperbolicLabs/hb/internal/config"
)

type noCompletionInput struct{ t *testing.T }

func (r noCompletionInput) Read([]byte) (int, error) {
	r.t.Error("completion read stdin")
	return 0, io.EOF
}

func completeCompute(t *testing.T, args ...string) string {
	t.Helper()
	root := cmd.NewRootCmd()
	root.SetArgs(append([]string{"__complete", "compute"}, args...))
	root.SetIn(noCompletionInput{t})
	var out, diagnostics bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&diagnostics)
	if err := root.ExecuteContext(t.Context()); err != nil {
		t.Fatalf("complete %q: %v (%s)", args, err, &diagnostics)
	}
	return out.String()
}

func TestMachineTypeCompletion(t *testing.T) {
	for _, verb := range []string{"discover", "rent"} {
		out := completeCompute(t, verb, "--type", "")
		if !strings.Contains(out, "vm\n") || !strings.Contains(out, "bare-metal\n") {
			t.Errorf("%s --type: got %q", verb, out)
		}
	}
}

func TestMachineIDCompletion(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "fixture-key")
	t.Setenv(config.EnvAPIURL, "http://unsafe.example.com")
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != hyperbolictest.PathActiveRentals || r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Errorf("unexpected completion request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"totalPages":1,"items":[{"rentalId":"r_a12"},{"rentalId":"r_b34"},{"rentalId":"r_a;invalid"}]}`)
	}))
	defer srv.Close()
	for _, verb := range []string{"show", "wait", "ssh", "terminate", "exec", "forward"} {
		out := completeCompute(t, verb, "--api-url", srv.URL, "r_a")
		if out != "r_a12\n:4\n" {
			t.Errorf("%s: completions = %q", verb, out)
		}
	}
	if requests.Load() != 6 {
		t.Fatalf("got %d requests for six completions", requests.Load())
	}
	t.Setenv(config.EnvAPIURL, srv.URL)
	for _, args := range [][]string{{"terminate", "--yes", "--api-url", "http://unsafe.example.com", ""}, {"exec", "r_a12", "--", ""}, {"wait", "r_a12", ""}} {
		if out := completeCompute(t, args...); out != ":4\n" {
			t.Errorf("%q: got %q", args, out)
		}
	}
	t.Setenv(config.EnvAPIKey, "")
	if out := completeCompute(t, "ssh", ""); out != ":4\n" || requests.Load() != 6 {
		t.Fatalf("unsafe URL, extra arguments or missing key: output %q, requests %d", out, requests.Load())
	}
}

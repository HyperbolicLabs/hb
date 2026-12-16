package compute

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/config"
)

// newRentalServer starts the SDK's fake API and points hb at it with its key.
func newRentalServer(t *testing.T) *hyperbolictest.Server {
	t.Helper()
	srv := hyperbolictest.NewServer(t)
	useAPI(t, srv.URL, srv.APIKey)
	return srv
}

// newReadAPI starts an authenticated, read-only fake API with custom responses.
func newReadAPI(t *testing.T, serve http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected request: %s %s (authorization present: %v)", r.Method, r.URL, r.Header.Get("Authorization") != "")
		}
		w.Header().Set("Content-Type", "application/json")
		serve(w, r)
	}))
	t.Cleanup(srv.Close)
	useAPI(t, srv.URL, "test-key")
	return srv.URL
}

func useAPI(t *testing.T, url, key string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIURL, url)
	t.Setenv(config.EnvAPIKey, key)
}

// seedRental creates a one-GPU rental on the fake and returns its ID.
func seedRental(t *testing.T, srv *hyperbolictest.Server, status hyperbolic.RentalStatus) string {
	t.Helper()
	r, err := srv.Client(t).Rentals.Create(t.Context(), hyperbolic.CreateRentalParams{
		RentalType: hyperbolic.RentalTypeVirtualMachine,
		GPUType:    hyperbolic.Ptr("h100"),
		GPUCount:   1,
		Label:      hyperbolic.Ptr("notebook"),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv.SetRentalStatus(r.RentalID, status)
	return r.RentalID
}

// rentalRequests counts the fake's rental and SSH key requests.
func rentalRequests(srv *hyperbolictest.Server) int {
	return srv.Requests(http.MethodGet, hyperbolictest.PathRentalOptions) +
		srv.Requests(http.MethodGet, hyperbolictest.PathActiveRentals) +
		srv.Requests(http.MethodGet, "/v2/on-demand/rental") +
		srv.Requests(http.MethodPost, hyperbolictest.PathRentals) +
		srv.Requests(http.MethodPost, hyperbolictest.PathTerminate) +
		srv.Requests(http.MethodGet, hyperbolictest.PathSSHKeys) +
		srv.Requests(http.MethodPost, hyperbolictest.PathSSHKeys)
}

// computeResult captures a command's output and error.
type computeResult struct {
	stdout, stderr string
	err            error
}

// runCompute executes a command with buffered output and, unless supplied, empty stdin.
func runCompute(ctx context.Context, cmd *naja.Command, args ...string) computeResult {
	var stdout, stderr bytes.Buffer
	cmd.SetArgs(args)
	if cmd.InOrStdin() == os.Stdin {
		cmd.SetIn(strings.NewReader(""))
	}
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	err := cmd.ExecuteContext(ctx)
	return computeResult{stdout: stdout.String(), stderr: stderr.String(), err: err}
}

// forbiddenInput fails the test if a command reads it.
type forbiddenInput struct{ t *testing.T }

func (r forbiddenInput) Read([]byte) (int, error) {
	r.t.Fatal("unexpected read from stdin")
	return 0, nil
}

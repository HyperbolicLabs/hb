// Package rentaltest provides fake APIs and command I/O for rental command tests.
package rentaltest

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

// NewServer starts the SDK's fake API and points hb at it with its key.
func NewServer(t *testing.T) *hyperbolictest.Server {
	t.Helper()
	srv := hyperbolictest.NewServer(t)
	useAPI(t, srv.URL, srv.APIKey)
	return srv
}

// NewReadAPI starts an authenticated, read-only fake API with custom responses.
func NewReadAPI(t *testing.T, serve http.HandlerFunc) string {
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

// SeedRental creates a one-GPU rental on the fake and returns its ID.
func SeedRental(t *testing.T, srv *hyperbolictest.Server, status hyperbolic.RentalStatus) string {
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

// Requests counts the fake's rental and SSH key requests.
func Requests(srv *hyperbolictest.Server) int {
	return srv.Requests(http.MethodGet, hyperbolictest.PathRentalOptions) +
		srv.Requests(http.MethodGet, hyperbolictest.PathActiveRentals) +
		srv.Requests(http.MethodGet, "/v2/on-demand/rental") +
		srv.Requests(http.MethodPost, hyperbolictest.PathRentals) +
		srv.Requests(http.MethodPost, hyperbolictest.PathTerminate) +
		srv.Requests(http.MethodGet, hyperbolictest.PathSSHKeys) +
		srv.Requests(http.MethodPost, hyperbolictest.PathSSHKeys)
}

// Result captures a command's output and error.
type Result struct {
	Stdout, Stderr string
	Err            error
}

// Run executes a command with buffered output and, unless supplied, empty stdin.
func Run(ctx context.Context, cmd *naja.Command, args ...string) Result {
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
	return Result{Stdout: stdout.String(), Stderr: stderr.String(), Err: err}
}

// ForbiddenInput fails the test if a command reads it.
type ForbiddenInput struct{ T *testing.T }

func (r ForbiddenInput) Read([]byte) (int, error) {
	r.T.Fatal("unexpected read from stdin")
	return 0, nil
}

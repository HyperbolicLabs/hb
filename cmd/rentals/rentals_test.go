package rentals

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
	"github.com/naja-go/naja"
	"github.com/oapi-codegen/nullable"

	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

// newServer starts the SDK's fake API and points hb at it with its key,
// keeping the developer's own key and config out of the test.
func newServer(t *testing.T) *hyperbolictest.Server {
	t.Helper()
	srv := hyperbolictest.NewServer(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIURL, srv.URL)
	t.Setenv(config.EnvAPIKey, srv.APIKey)
	return srv
}

// rent creates a one-GPU rental on the fake and returns its id.
func rent(t *testing.T, srv *hyperbolictest.Server, status hyperbolic.RentalStatus) string {
	t.Helper()
	r, err := srv.Client(t).Rentals.Create(context.Background(), hyperbolic.CreateRentalParams{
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

// requests counts every request the commands can make.
func requests(srv *hyperbolictest.Server) int {
	return srv.Requests(http.MethodGet, hyperbolictest.PathRentalOptions) +
		srv.Requests(http.MethodGet, hyperbolictest.PathActiveRentals) +
		srv.Requests(http.MethodGet, "/v2/on-demand/rental") +
		srv.Requests(http.MethodPost, hyperbolictest.PathRentals) +
		srv.Requests(http.MethodPost, hyperbolictest.PathTerminate) +
		srv.Requests(http.MethodGet, hyperbolictest.PathSSHKeys) +
		srv.Requests(http.MethodPost, hyperbolictest.PathSSHKeys)
}

type result struct {
	stdout, stderr string
	err            error
}

type forbiddenInput struct{ t *testing.T }

func (r forbiddenInput) Read([]byte) (int, error) {
	r.t.Fatal("read stdin before validating the API URL")
	return 0, nil
}

func run(ctx context.Context, cmd *naja.Command, args ...string) result {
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
	return result{stdout.String(), stderr.String(), err}
}

func TestStatusTable(t *testing.T) {
	srv := newServer(t)
	got := run(context.Background(), NewStatusCmd())
	if got.err != nil || !strings.Contains(got.stdout, "No active rentals") {
		t.Fatalf("empty status = %+v", got)
	}

	id := rent(t, srv, hyperbolic.RentalStatusRunning)
	got = run(context.Background(), NewStatusCmd())
	if got.err != nil {
		t.Fatal(got.err)
	}
	for _, want := range []string{"ID", id, "notebook", "1x h100", "Running", "on-demand", "$2.75", "us-central-1", "ubuntu@203.0.113.10"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("status output does not contain %q:\n%s", want, got.stdout)
		}
	}

	got = run(context.Background(), NewStatusCmd(), "--json")
	var listed []map[string]any
	if err := json.Unmarshal([]byte(got.stdout), &listed); err != nil || len(listed) != 1 || listed[0]["rentalId"] != id {
		t.Fatalf("status --json = %s (%v)", got.stdout, err)
	}
	if _, ok := listed[0]["sshEndpoints"]; !ok {
		t.Errorf("status --json lost sshEndpoints: %s", got.stdout)
	}
}

// Rental commands validate configuration before reading input or sending requests.
func TestPreparationRejectsBadConfigWithoutRequests(t *testing.T) {
	commands := []struct {
		name string
		new  func() *naja.Command
		args []string
	}{
		{"status", NewStatusCmd, nil},
		{"wait", NewWaitCmd, []string{"rnt_x"}},
		{"rent", NewRentCmd, []string{"h100", "--yes"}},
		{"terminate", NewTerminateCmd, []string{"rnt_x", "--yes"}},
	}
	for _, tc := range commands {
		t.Run(tc.name+" unsafe URL", func(t *testing.T) {
			srv := newServer(t)
			args := append([]string{"--api-url", "http://remote.example.com"}, tc.args...)
			cmd := tc.new()
			cmd.SetIn(forbiddenInput{t})
			got := run(context.Background(), cmd, args...)
			if got.err == nil || !strings.Contains(got.err.Error(), "refusing plaintext") {
				t.Fatalf("error = %v, want the unsafe URL refused", got.err)
			}
			if requests(srv) != 0 || got.stdout != "" {
				t.Fatalf("ran before refusing: requests=%d stdout=%q", requests(srv), got.stdout)
			}
		})
		t.Run(tc.name+" no key", func(t *testing.T) {
			srv := newServer(t)
			t.Setenv(config.EnvAPIKey, "")
			got := run(context.Background(), tc.new(), tc.args...)
			if got.err == nil || !strings.Contains(got.err.Error(), "hb account key set") {
				t.Fatalf("error = %v, want a pointer to hb account key set", got.err)
			}
			if requests(srv) != 0 {
				t.Fatalf("sent %d requests without a key", requests(srv))
			}
		})
	}
}

func TestRejectedKeyIsExplained(t *testing.T) {
	newServer(t)
	t.Setenv(config.EnvAPIKey, "sk_wrong")
	got := run(context.Background(), NewStatusCmd())
	if got.err == nil || !strings.Contains(got.err.Error(), "run `hb account key`") {
		t.Fatalf("error = %v", got.err)
	}
}

func TestStatusCellShowsOnlyARealSpotInterruption(t *testing.T) {
	r := hyperbolic.RentalWithStatus{Status: hyperbolic.RentalStatusRunning}
	r.SpotInterruptAt = nullable.NewNullableWithValue(time.Time{})
	if got := statusCell(r); got.Text != "Running" || got.Tone != ui.Good {
		t.Errorf("zero interrupt time = %+v, want plain Running", got)
	}
	r.SpotInterruptAt = nullable.NewNullableWithValue(time.Date(2026, 12, 10, 15, 4, 0, 0, time.UTC))
	if got := statusCell(r); got.Text != "Running, interrupted at 3:04PM UTC" || got.Tone != ui.Warn {
		t.Errorf("scheduled interrupt = %+v", got)
	}
	r.SpotInterruptAt.SetNull()
	if got := statusCell(r); got.Text != "Running" {
		t.Errorf("null interrupt time = %+v", got)
	}
}

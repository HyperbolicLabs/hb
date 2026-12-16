package compute

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
	"github.com/naja-go/naja"
)

const testPublicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIHRlc3Qta2V5LWZvci1oYi1yZW50YWxzLXVwLXRlc3Q me@laptop"

// fastUp returns an up command that polls in milliseconds and whose SSH probe
// reports ready, since the fake's endpoints are documentation addresses.
func fastUp() *naja.Command {
	return newUpCmd(&upCommander{
		pollInterval: time.Millisecond,
		ready:        func(context.Context, hyperbolic.SSHEndpoint) bool { return true },
	})
}

func onlyRental(t *testing.T, srv *hyperbolictest.Server) hyperbolic.RentalWithStatus {
	t.Helper()
	active := srv.ActiveRentals()
	if len(active) != 1 {
		t.Fatalf("active rentals = %d, want 1", len(active))
	}
	return active[0]
}

func TestUpRentsTheCheapestMatch(t *testing.T) {
	srv := newRentalServer(t)
	got := runCompute(context.Background(), fastUp(), "--gpu", "H100")
	if got.err != nil {
		t.Fatal(got.err)
	}
	r := onlyRental(t, srv)
	if strings.TrimSpace(got.stdout) != r.RentalID {
		t.Errorf("stdout = %q, want only the rental id %s", got.stdout, r.RentalID)
	}
	if r.GPUCount != 1 || r.Region != "us-central-1" || !strings.HasPrefix(r.Label.GetOrEmpty(), "hb-") {
		t.Errorf("rented %+v", r)
	}
	for _, want := range []string{"Renting 1x h100 in us-central-1 for $2.75/hr", "is starting"} {
		if !strings.Contains(got.stderr, want) {
			t.Errorf("stderr does not contain %q: %s", want, got.stderr)
		}
	}
}

func TestUpPassesTheOptionsNetwork(t *testing.T) {
	srv := newRentalServer(t)
	// The fake only matches the 8-GPU option when the request names its
	// InfiniBand network. Its default fixture reports 2 available for that
	// option, but the live API counts GPUs, so give it room for one rental.
	srv.SetRentalOptions(
		hyperbolictest.VirtualMachineOption(hyperbolic.VirtualMachineOption{Enabled: true, CostPerHourCents: 2200, Region: "us-central-1", GPUType: "h100", GPUCount: 8, ConnectionType: hyperbolic.ConnectionTypeInfiniband, TotalAvailable: hyperbolic.Ptr(16)}),
		hyperbolictest.VirtualMachineOption(hyperbolic.VirtualMachineOption{Enabled: true, CostPerHourCents: 2600, Region: "ca-east-1", GPUType: "h100", GPUCount: 8, ConnectionType: hyperbolic.ConnectionTypeEthernet}),
	)
	got := runCompute(context.Background(), fastUp(), "--gpu", "h100", "--count", "8", "--label", "training")
	if got.err != nil {
		t.Fatal(got.err)
	}
	if r := onlyRental(t, srv); r.GPUCount != 8 || r.Region != "us-central-1" || r.Label.GetOrEmpty() != "training" {
		t.Errorf("rented %+v", r)
	}
}

func TestUpExplainsWhatIsAvailable(t *testing.T) {
	srv := newRentalServer(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--gpu", "h100", "--count", "2"}, "it comes with 1, 8 GPUs"},
		{[]string{"--gpu", "h100", "--region", "ca-east-1"}, "no h100 vm with 1 GPUs is available on demand in ca-east-1"},
		{[]string{"--gpu", "b300"}, "hb compute discover b300"},
	} {
		got := runCompute(context.Background(), fastUp(), tc.args...)
		if got.err == nil || !strings.Contains(got.err.Error(), tc.want) {
			t.Errorf("up %q = %v, want %q", tc.args, got.err, tc.want)
		}
	}
	if n := srv.Requests(http.MethodPost, hyperbolictest.PathRentals); n != 0 {
		t.Errorf("sent %d create requests", n)
	}
}

func TestUpFlagErrors(t *testing.T) {
	newRentalServer(t)
	priv := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(priv, []byte("-----BEGIN OPENSSH PRIVATE KEY-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "--gpu is required"},
		{[]string{"--gpu", "h100", "--count", "0"}, "--count must be 1 or more"},
		{[]string{"--gpu", "h100", "--type", "container"}, "--type must be vm or bare-metal"},
		{[]string{"--gpu", "h100", "--ssh-key", priv}, "pass the .pub file"},
		{[]string{"--gpu", "h100", "--wait", "--timeout", "0s"}, "--timeout must be more than 0"},
	} {
		got := runCompute(context.Background(), fastUp(), tc.args...)
		if got.err == nil || !strings.Contains(got.err.Error(), tc.want) {
			t.Errorf("up %q = %v, want %q", tc.args, got.err, tc.want)
		}
	}
}

func TestUpRejectsUnsafeURLBeforeReadingSSHKeyFile(t *testing.T) {
	srv := newRentalServer(t)
	missingKey := filepath.Join(t.TempDir(), "nonexistent.pub")
	got := runCompute(t.Context(), fastUp(), "--gpu", "h100", "--api-url", "http://api.example.test", "--ssh-key", missingKey)
	if got.err == nil || !strings.Contains(got.err.Error(), "not a valid API URL") || strings.Contains(got.err.Error(), missingKey) {
		t.Fatalf("up = %v, want invalid URL without attempting to read the key file", got.err)
	}
	if n := rentalRequests(srv); n != 0 {
		t.Errorf("sent %d API requests, want none", n)
	}
}

func TestUpSavesANewSSHKeyOnce(t *testing.T) {
	srv := newRentalServer(t)
	pub := filepath.Join(t.TempDir(), "id_ed25519.pub")
	if err := os.WriteFile(pub, []byte(testPublicKey+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got := runCompute(context.Background(), fastUp(), "--gpu", "h100", "--ssh-key", pub); got.err != nil {
			t.Fatal(got.err)
		}
	}
	keys := srv.SSHKeys()
	if len(keys) != 2 {
		t.Fatalf("saved keys = %d, want the default plus the new one", len(keys))
	}
	for _, r := range srv.ActiveRentals() {
		if ids := srv.RentalSSHKeyIDs(r.RentalID); len(ids) != 1 || ids[0] != keys[1].ID {
			t.Errorf("rental %s authorized keys %v, want [%d]", r.RentalID, ids, keys[1].ID)
		}
	}
}

func TestUpRecoversARentalCreatedByAFailedRequest(t *testing.T) {
	srv := newRentalServer(t)
	srv.InjectFault(hyperbolictest.Fault{Method: http.MethodPost, Path: hyperbolictest.PathRentals, Status: http.StatusBadGateway, AfterCommit: true})
	got := runCompute(context.Background(), fastUp(), "--gpu", "h100")
	if got.err != nil {
		t.Fatalf("up = %v; stderr %s", got.err, got.stderr)
	}
	r := onlyRental(t, srv)
	if strings.TrimSpace(got.stdout) != r.RentalID || !strings.Contains(got.stderr, "failed partway") {
		t.Errorf("stdout %q stderr %q", got.stdout, got.stderr)
	}
	if n := srv.Requests(http.MethodPost, hyperbolictest.PathRentals); n != 1 {
		t.Errorf("sent %d create requests, want exactly 1", n)
	}
}

func TestUpDoesNotRetryAnUnknownOutcome(t *testing.T) {
	srv := newRentalServer(t)
	srv.InjectFault(hyperbolictest.Fault{Method: http.MethodPost, Path: hyperbolictest.PathRentals, Status: http.StatusBadGateway})
	got := runCompute(context.Background(), fastUp(), "--gpu", "h100", "--label", "job-7")
	if got.err == nil || !strings.Contains(got.err.Error(), "could not tell whether the rental was created") || !strings.Contains(got.err.Error(), "job-7") {
		t.Fatalf("up = %v", got.err)
	}
	if n := srv.Requests(http.MethodPost, hyperbolictest.PathRentals); n != 1 || len(srv.ActiveRentals()) != 0 {
		t.Errorf("create requests = %d, rentals = %d", n, len(srv.ActiveRentals()))
	}
}

// becomes moves the first rental the fake creates to status.
func becomes(t *testing.T, srv *hyperbolictest.Server, status hyperbolic.RentalStatus) {
	t.Helper()
	go func() {
		for range 1000 {
			if active := srv.ActiveRentals(); len(active) > 0 {
				time.Sleep(5 * time.Millisecond) // let up see Pending first
				srv.SetRentalStatus(active[0].RentalID, status)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
}

func TestUpWait(t *testing.T) {
	srv := newRentalServer(t)
	becomes(t, srv, hyperbolic.RentalStatusRunning)
	got := runCompute(context.Background(), fastUp(), "--gpu", "h100", "--wait", "--json")
	if got.err != nil {
		t.Fatalf("up --wait = %v; stderr %s", got.err, got.stderr)
	}
	var r map[string]any
	if err := json.Unmarshal([]byte(got.stdout), &r); err != nil || r["status"] != "Running" || r["sshEndpoints"] == nil {
		t.Fatalf("stdout = %s (%v)", got.stdout, err)
	}
	for _, want := range []string{"is Pending.", "is Running.", "accepts SSH"} {
		if !strings.Contains(got.stderr, want) {
			t.Errorf("stderr does not contain %q: %s", want, got.stderr)
		}
	}
}

func TestUpWaitWaitsForSSH(t *testing.T) {
	srv := newRentalServer(t)
	becomes(t, srv, hyperbolic.RentalStatusRunning)
	probes := 0
	cmd := newUpCmd(&upCommander{pollInterval: time.Millisecond, ready: func(context.Context, hyperbolic.SSHEndpoint) bool {
		probes++
		return probes >= 3
	}})
	if got := runCompute(context.Background(), cmd, "--gpu", "h100", "--wait"); got.err != nil {
		t.Fatal(got.err)
	}
	if probes != 3 {
		t.Errorf("probed %d times, want until SSH answered", probes)
	}
}

func TestUpWaitStopsOnFailure(t *testing.T) {
	srv := newRentalServer(t)
	becomes(t, srv, hyperbolic.RentalStatusFailed)
	got := runCompute(context.Background(), fastUp(), "--gpu", "h100", "--wait")
	if got.err == nil || !strings.Contains(got.err.Error(), "is Failed, so it will not accept SSH") {
		t.Fatalf("up --wait = %v", got.err)
	}
}

func TestUpWaitTimeoutSaysTheRentalIsStillBilling(t *testing.T) {
	srv := newRentalServer(t)
	got := runCompute(context.Background(), fastUp(), "--gpu", "h100", "--wait", "--timeout", "30ms")
	id := onlyRental(t, srv).RentalID
	if got.err == nil {
		t.Fatal("up --wait succeeded on a rental that never ran")
	}
	for _, want := range []string{"did not accept SSH within 30ms", "still running and billing", "hb compute terminate " + id} {
		if !strings.Contains(got.err.Error(), want) {
			t.Errorf("error %q does not contain %q", got.err, want)
		}
	}
}

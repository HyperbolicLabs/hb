package rent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/rentalcmd"
	"github.com/HyperbolicLabs/hb/internal/rentalcmd/rentaltest"
	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
)

const testPublicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGhiLXJlbnQtdGVzdC1wdWJsaWMta2V5LTEyMzQ1Njc4 me@laptop"

// fastRent returns a rent command that polls in milliseconds and whose SSH probe
// reports ready, since the fake's endpoints are documentation addresses.
func fastRent() *naja.Command {
	return newRentCmd(&rentCommander{
		probe: rentalcmd.SSHWait{
			PollInterval: time.Millisecond,
			Ready:        func(context.Context, hyperbolic.SSHEndpoint) bool { return true },
		},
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

func TestRentRentsTheCheapestMatch(t *testing.T) {
	srv := rentaltest.NewServer(t)
	got := rentaltest.Run(context.Background(), fastRent(), "H100", "--yes")
	if got.Err != nil {
		t.Fatal(got.Err)
	}
	r := onlyRental(t, srv)
	if got.Stdout != r.RentalID+"\n" {
		t.Errorf("stdout = %q, want only the rental ID %s and a newline", got.Stdout, r.RentalID)
	}
	if ids := srv.RentalSSHKeyIDs(r.RentalID); len(ids) != 1 || ids[0] != srv.SSHKeys()[0].ID {
		t.Errorf("authorized keys = %v, want the one saved key", ids)
	}
	if r.GPUCount != 1 || r.Region != "us-central-1" || !strings.HasPrefix(r.Label.GetOrEmpty(), "hb-") {
		t.Errorf("rented %+v", r)
	}
	for _, want := range []string{"1 × h100 · VM · us-central-1 · on demand · $2.75/hr total", "Authorize saved SSH key", "Billing continues", "is starting", "hb status " + r.RentalID, "hb terminate " + r.RentalID} {
		if !strings.Contains(got.Stderr, want) {
			t.Errorf("stderr does not contain %q: %s", want, got.Stderr)
		}
	}
}

func TestRentPassesTheOptionsNetwork(t *testing.T) {
	srv := rentaltest.NewServer(t)
	// The fake only matches the 8-GPU option when the request names its
	// InfiniBand network. Its default fixture reports 2 available for that
	// option, but the live API counts GPUs, so give it room for one rental.
	srv.SetRentalOptions(
		hyperbolictest.VirtualMachineOption(hyperbolic.VirtualMachineOption{Enabled: true, CostPerHourCents: 2200, Region: "us-central-1", GPUType: "h100", GPUCount: 8, ConnectionType: hyperbolic.ConnectionTypeInfiniband, TotalAvailable: hyperbolic.Ptr(16)}),
		hyperbolictest.VirtualMachineOption(hyperbolic.VirtualMachineOption{Enabled: true, CostPerHourCents: 2600, Region: "ca-east-1", GPUType: "h100", GPUCount: 8, ConnectionType: hyperbolic.ConnectionTypeEthernet}),
	)
	got := rentaltest.Run(context.Background(), fastRent(), "h100", "--yes", "--count", "8", "--label", "training")
	if got.Err != nil {
		t.Fatal(got.Err)
	}
	if r := onlyRental(t, srv); r.GPUCount != 8 || r.Region != "us-central-1" || r.Label.GetOrEmpty() != "training" {
		t.Errorf("rented %+v", r)
	}
}

func TestRentExplainsWhatIsAvailable(t *testing.T) {
	srv := rentaltest.NewServer(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"h100", "--yes", "--count", "2"}, "available sizes: 1"},
		{[]string{"h100", "--yes", "--region", "ca-east-1"}, "no 1 × h100 VM is available on demand in ca-east-1"},
		{[]string{"b300", "--yes"}, "hb gpus b300 --count 1"},
		{[]string{"h10", "--yes"}, "no 1 × h10 VM"},
	} {
		got := rentaltest.Run(context.Background(), fastRent(), tc.args...)
		if got.Err == nil || !strings.Contains(got.Err.Error(), tc.want) {
			t.Errorf("rent %q = %v, want %q", tc.args, got.Err, tc.want)
		}
	}
	if n := srv.Requests(http.MethodPost, hyperbolictest.PathRentals); n != 0 {
		t.Errorf("sent %d create requests", n)
	}
}

func TestRentFlagErrors(t *testing.T) {
	rentaltest.NewServer(t)
	priv := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(priv, []byte("-----BEGIN OPENSSH PRIVATE KEY-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "MODEL is required"},
		{[]string{"--gpu", "h100", "--yes"}, "unknown flag"},
		{[]string{"h100", "l40", "--yes"}, "accepts 1 arg"},
		{[]string{"h100", "--yes", "--count", "0"}, "--count must be 1 or more"},
		{[]string{"h100", "--yes", "--type", "container"}, "--type must be vm or bare-metal"},
		{[]string{"h100", "--yes", "--ssh-key", priv}, "pass the .pub file"},
		{[]string{"h100", "--yes", "--ssh-key-id", "0"}, "--ssh-key-id must be a positive ID"},
		{[]string{"h100", "--yes", "--ssh-key-id", "1", "--ssh-key", priv}, "not both"},
		{[]string{"h100", "--yes", "--output", "ndjson"}, "unknown output format"},
		{[]string{"h100", "--yes", "--wait", "--timeout", "0s"}, "--timeout must be more than 0"},
	} {
		got := rentaltest.Run(context.Background(), fastRent(), tc.args...)
		if got.Err == nil || !strings.Contains(got.Err.Error(), tc.want) {
			t.Errorf("rent %q = %v, want %q", tc.args, got.Err, tc.want)
		}
	}
}

func TestRentRejectsUnsafeURLBeforeReadingSSHKeyFile(t *testing.T) {
	srv := rentaltest.NewServer(t)
	missingKey := filepath.Join(t.TempDir(), "nonexistent.pub")
	for _, flags := range [][]string{nil, {"--yes"}} {
		cmd := NewRentCmd()
		cmd.SetIn(rentaltest.ForbiddenInput{T: t})
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(append([]string{"h100", "--api-url", "http://api.example.test", "--ssh-key", missingKey}, flags...))
		err := cmd.ExecuteContext(t.Context())
		if err == nil || !strings.Contains(err.Error(), "not a valid API URL") || strings.Contains(err.Error(), missingKey) {
			t.Fatalf("rent = %v, want invalid URL without attempting to read the key file", err)
		}
	}
	if n := rentaltest.Requests(srv); n != 0 {
		t.Errorf("sent %d API requests, want none", n)
	}
}

func TestRentSavesANewSSHKeyOnce(t *testing.T) {
	srv := rentaltest.NewServer(t)
	pub := rentKeyFile(t, testPublicKey)
	for range 2 {
		if got := rentaltest.Run(context.Background(), fastRent(), "h100", "--yes", "--ssh-key", pub); got.Err != nil {
			t.Fatal(got.Err)
		}
	}
	keys := srv.SSHKeys()
	if len(keys) != 2 || srv.Requests(http.MethodPost, hyperbolictest.PathSSHKeys) != 1 {
		t.Fatalf("saved keys = %d, want the default plus the new one and exactly one key create request", len(keys))
	}
	if strings.Contains(keys[1].PublicKey, "me@laptop") {
		t.Errorf("the local comment was uploaded with the public key")
	}
	for _, r := range srv.ActiveRentals() {
		if ids := srv.RentalSSHKeyIDs(r.RentalID); len(ids) != 1 || ids[0] != keys[1].ID {
			t.Errorf("rental %s authorized keys %v, want [%d]", r.RentalID, ids, keys[1].ID)
		}
	}
}

func TestRentRecoversARentalCreatedByAFailedRequest(t *testing.T) {
	srv := rentaltest.NewServer(t)
	srv.InjectFault(hyperbolictest.Fault{Method: http.MethodPost, Path: hyperbolictest.PathRentals, Status: http.StatusBadGateway, AfterCommit: true})
	got := rentaltest.Run(context.Background(), fastRent(), "h100", "--yes")
	if got.Err != nil {
		t.Fatalf("rent = %v; stderr %s", got.Err, got.Stderr)
	}
	r := onlyRental(t, srv)
	if strings.TrimSpace(got.Stdout) != r.RentalID || !strings.Contains(got.Stderr, "failed partway") {
		t.Errorf("stdout %q stderr %q", got.Stdout, got.Stderr)
	}
	if n := srv.Requests(http.MethodPost, hyperbolictest.PathRentals); n != 1 {
		t.Errorf("sent %d create requests, want exactly 1", n)
	}
}

func TestRentDoesNotRetryAnUnknownOutcome(t *testing.T) {
	srv := rentaltest.NewServer(t)
	srv.InjectFault(hyperbolictest.Fault{Method: http.MethodPost, Path: hyperbolictest.PathRentals, Status: http.StatusBadGateway})
	got := rentaltest.Run(context.Background(), fastRent(), "h100", "--yes", "--label", "job-7")
	if !hyperbolic.IsOutcomeUnknown(got.Err) || !strings.Contains(got.Err.Error(), "could not tell whether the rental was created") || !strings.Contains(got.Err.Error(), "job-7") {
		t.Fatalf("rent = %v", got.Err)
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
				time.Sleep(5 * time.Millisecond) // let rent see Pending first
				srv.SetRentalStatus(active[0].RentalID, status)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
}

func TestRentWait(t *testing.T) {
	srv := rentaltest.NewServer(t)
	becomes(t, srv, hyperbolic.RentalStatusRunning)
	got := rentaltest.Run(context.Background(), fastRent(), "h100", "--yes", "--wait", "--json")
	if got.Err != nil {
		t.Fatalf("rent --wait = %v; stderr %s", got.Err, got.Stderr)
	}
	var r map[string]any
	if err := json.Unmarshal([]byte(got.Stdout), &r); err != nil || r["status"] != "Running" || r["sshEndpoints"] == nil {
		t.Fatalf("stdout = %s (%v)", got.Stdout, err)
	}
	for _, want := range []string{"is Pending.", "is Running.", "accepts SSH"} {
		if !strings.Contains(got.Stderr, want) {
			t.Errorf("stderr does not contain %q: %s", want, got.Stderr)
		}
	}
}

func TestRentWaitWaitsForSSH(t *testing.T) {
	srv := rentaltest.NewServer(t)
	becomes(t, srv, hyperbolic.RentalStatusRunning)
	probes := 0
	var stdout, stderr bytes.Buffer
	ready := func(context.Context, hyperbolic.SSHEndpoint) bool {
		id := onlyRental(t, srv).RentalID
		if stdout.Len() != 0 || !strings.Contains(stderr.String(), id+" is starting. Waiting for SSH") {
			t.Errorf("before SSH was ready: stdout %q, stderr %q; want ID only on stderr", &stdout, &stderr)
		}
		probes++
		return probes >= 3
	}
	cmd := newRentCmd(&rentCommander{probe: rentalcmd.SSHWait{PollInterval: time.Millisecond, Ready: ready}})
	cmd.SetArgs([]string{"h100", "--yes", "--wait"})
	cmd.SetIn(rentaltest.ForbiddenInput{T: t})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	if probes != 3 {
		t.Errorf("probed %d times, want until SSH answered", probes)
	}
	id := onlyRental(t, srv).RentalID
	if stdout.String() != id+"\n" || !strings.Contains(stderr.String(), "hb ssh "+id) {
		t.Errorf("after SSH was ready: stdout %q, stderr %q; want ID on stdout and SSH hint on stderr", &stdout, &stderr)
	}
}

func TestRentWaitStopsOnFailure(t *testing.T) {
	srv := rentaltest.NewServer(t)
	becomes(t, srv, hyperbolic.RentalStatusFailed)
	got := rentaltest.Run(context.Background(), fastRent(), "h100", "--yes", "--wait")
	if got.Err == nil || !strings.Contains(got.Err.Error(), "is Failed, so it will not accept SSH") {
		t.Fatalf("rent --wait = %v", got.Err)
	}
}

func TestRentWaitTimeoutSaysTheRentalIsStillBilling(t *testing.T) {
	srv := rentaltest.NewServer(t)
	got := rentaltest.Run(context.Background(), fastRent(), "h100", "--yes", "--wait", "--timeout", "30ms")
	id := onlyRental(t, srv).RentalID
	if got.Err == nil || got.Stdout != "" || !strings.Contains(got.Stderr, "Rental "+id+" is starting. Waiting for SSH") {
		t.Fatalf("rent --wait should fail with the ID only on stderr: %+v", got)
	}
	for _, want := range []string{"did not accept SSH within 30ms", "may still be billing", "hb status " + id, "hb wait " + id, "hb terminate " + id} {
		if !strings.Contains(got.Err.Error(), want) {
			t.Errorf("error %q does not contain %q", got.Err, want)
		}
	}
}

func TestRentRequiresYesWithNoninteractiveOrJSONOutput(t *testing.T) {
	for _, flags := range [][]string{nil, {"--json"}, {"--output", "json"}} {
		t.Run(strings.Join(flags, " "), func(t *testing.T) {
			srv := rentaltest.NewServer(t)
			cmd := NewRentCmd()
			var stdout bytes.Buffer
			cmd.SetIn(rentaltest.ForbiddenInput{T: t})
			cmd.SetOut(&stdout)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(append([]string{"h100", "--ssh-key", rentKeyFile(t, testPublicKey)}, flags...))
			err := cmd.ExecuteContext(t.Context())
			if err == nil || !strings.Contains(err.Error(), "pass --yes") || rentaltest.Requests(srv) != 0 || stdout.Len() != 0 {
				t.Fatalf("rent = %v, stdout %q, %d API requests; want a --yes error with no work done", err, &stdout, rentaltest.Requests(srv))
			}
		})
	}
}

func TestRentYesDoesNotCarryOverToTheNextExecution(t *testing.T) {
	srv := rentaltest.NewServer(t)
	cmd := NewRentCmd()
	for _, flags := range [][]string{{"--yes"}, {"--yes", "h100", "--bogus"}} {
		if got := rentaltest.Run(t.Context(), cmd, flags...); got.Err == nil {
			t.Fatalf("invalid invocation %v unexpectedly succeeded", flags)
		}
		if got := rentaltest.Run(t.Context(), cmd, "h100"); got.Err == nil || !strings.Contains(got.Err.Error(), "pass --yes") {
			t.Fatalf("after invalid invocation %v, rent = %+v; want a --yes error", flags, got)
		}
	}
	if got := rentaltest.Run(t.Context(), cmd, "h100", "--yes"); got.Err != nil {
		t.Fatal(got.Err)
	}
	got := rentaltest.Run(t.Context(), cmd, "h100")
	if got.Err == nil || !strings.Contains(got.Err.Error(), "pass --yes") || srv.Requests(http.MethodPost, hyperbolictest.PathRentals) != 1 {
		t.Fatalf("second invocation = %+v; want a --yes error and one create total", got)
	}
}

type rentPreviewWriter func(string)

func (w rentPreviewWriter) Write(p []byte) (int, error) {
	w(string(p))
	return len(p), nil
}

func TestRentCancellationAtPreviewPreventsBothWrites(t *testing.T) {
	srv := rentaltest.NewServer(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stdout bytes.Buffer
	cmd := NewRentCmd()
	cmd.SetIn(rentaltest.ForbiddenInput{T: t})
	cmd.SetOut(&stdout)
	cmd.SetErr(rentPreviewWriter(func(detail string) {
		if !strings.Contains(detail, "Billing continues") {
			return
		}
		for _, want := range []string{`"training"`, "VM", "us-central-1", "on demand", "$2.75/hr total", `Save public key "id_ed25519.pub"`, "SHA256:", "Billing continues"} {
			if !strings.Contains(detail, want) {
				t.Errorf("preview does not contain %q: %s", want, detail)
			}
		}
		assertNoRentWrites(t, srv)
		cancel()
	}))
	cmd.SetArgs([]string{"h100", "--label", "training", "--ssh-key", rentKeyFile(t, testPublicKey), "--yes"})
	if err := cmd.ExecuteContext(ctx); !errors.Is(err, context.Canceled) || stdout.Len() != 0 {
		t.Fatalf("rent = %v, stdout %q; want cancellation", err, &stdout)
	}
	assertNoRentWrites(t, srv)
}

func TestRentExplicitLabelCannotBeUsedToRecover(t *testing.T) {
	for _, afterCommit := range []bool{false, true} {
		t.Run("after commit="+strconv.FormatBool(afterCommit), func(t *testing.T) {
			srv := rentaltest.NewServer(t)
			seedRentLabel(t, srv, "notebook")
			srv.InjectFault(hyperbolictest.Fault{Method: http.MethodPost, Path: hyperbolictest.PathRentals, Status: http.StatusBadGateway, AfterCommit: afterCommit})
			got := rentaltest.Run(t.Context(), fastRent(), "h100", "--label", "notebook", "--yes")
			if !hyperbolic.IsOutcomeUnknown(got.Err) || got.Stdout != "" {
				t.Fatalf("rent = %+v; a user label must never recover an unknown outcome", got)
			}
			for _, want := range []string{"hb status", "same API settings", "notebook", "us-central-1", "missing or ambiguous"} {
				if !strings.Contains(got.Err.Error(), want) {
					t.Errorf("rent error does not contain %q: %v", want, got.Err)
				}
			}
			if n := srv.Requests(http.MethodPost, hyperbolictest.PathRentals); n != 2 {
				t.Errorf("create requests = %d, want the seed and exactly one attempt", n)
			}
		})
	}
}

func TestRentRecoveryRejectsDuplicateGeneratedLabelAcrossPages(t *testing.T) {
	srv := rentaltest.NewServer(t)
	srv.SetMaxPageSize(1)
	c := rentCommander{generatedLabel: true, rentalLabel: "hb-dup", count: 1, rentalType: hyperbolic.RentalTypeVirtualMachine}
	cmd := newRentCmd(&c)
	if err := c.session.Prepare(cmd); err != nil {
		t.Fatal(err)
	}
	seedRentLabel(t, srv, c.rentalLabel)
	seedRentLabel(t, srv, c.rentalLabel)
	option := rentaloptions.RentalOption{GPUType: "h100", Region: "us-central-1"}
	if id := c.recoverByLabel(t.Context(), time.Now(), option); id != "" {
		t.Fatalf("duplicate label recovered as %s", id)
	}
	if n := srv.Requests(http.MethodGet, hyperbolictest.PathActiveRentals); n != 2 {
		t.Errorf("got %d active rental pages, want two", n)
	}
}

func seedRentLabel(t *testing.T, srv *hyperbolictest.Server, label string) {
	t.Helper()
	_, err := srv.Client(t).Rentals.Create(t.Context(), hyperbolic.CreateRentalParams{
		RentalType: hyperbolic.RentalTypeVirtualMachine, GPUType: hyperbolic.Ptr("h100"), GPUCount: 1, Label: &label,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRentOutputJSONAliasWritesOneValue(t *testing.T) {
	srv := rentaltest.NewServer(t)
	got := rentaltest.Run(t.Context(), NewRentCmd(), "h100", "--yes", "--output", "json")
	if got.Err != nil {
		t.Fatal(got.Err)
	}
	id := onlyRental(t, srv).RentalID
	var result struct {
		RentalID string `json:"rentalId"`
	}
	if err := json.Unmarshal([]byte(got.Stdout), &result); err != nil || result.RentalID != id {
		t.Errorf("stdout = %q (%v), want exactly one rental JSON value", got.Stdout, err)
	}
	if !strings.Contains(got.Stderr, "$2.75/hr total") || strings.Contains(got.Stderr, "[y/N]") {
		t.Errorf("stderr = %q, want a plan without a prompt", got.Stderr)
	}
}

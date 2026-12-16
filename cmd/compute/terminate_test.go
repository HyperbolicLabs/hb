package compute

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
)

func TestTerminateWithYes(t *testing.T) {
	srv := newRentalServer(t)
	id := seedRental(t, srv, hyperbolic.RentalStatusRunning)
	got := runCompute(context.Background(), NewTerminateCmd(), id, "--yes")
	if got.err != nil || !strings.Contains(got.stdout, "Termination requested for machine "+id) || !strings.Contains(got.stdout, "hb compute show "+id) {
		t.Fatalf("terminate = %+v", got)
	}
	if len(srv.ActiveRentals()) != 0 {
		t.Error("rental was not terminated")
	}

	got = runCompute(context.Background(), NewTerminateCmd(), id, "--yes")
	if got.err == nil || !strings.Contains(got.err.Error(), "has already ended") {
		t.Errorf("second terminate = %v", got.err)
	}
}

func TestTerminateRequiresConfirmation(t *testing.T) {
	srv := newRentalServer(t)
	id := seedRental(t, srv, hyperbolic.RentalStatusRunning)
	for _, args := range [][]string{{id}, {id, "--json"}} {
		got := runCompute(t.Context(), NewTerminateCmd(), args...)
		if got.err == nil || !strings.Contains(got.err.Error(), "pass --yes") {
			t.Fatalf("terminate %v = %v", args, got.err)
		}
	}
	if srv.Requests(http.MethodGet, "/v2/on-demand/rental") != 0 || len(srv.ActiveRentals()) != 1 {
		t.Error("terminate acted before refusing")
	}
	got := runCompute(t.Context(), NewTerminateCmd(), id, "--yes", "--json")
	if got.err != nil || !json.Valid([]byte(got.stdout)) || len(srv.ActiveRentals()) != 0 {
		t.Fatalf("terminate --json --yes = %+v", got)
	}
}

func TestTerminateDoesNotReuseConfirmation(t *testing.T) {
	srv := newRentalServer(t)
	first := seedRental(t, srv, hyperbolic.RentalStatusRunning)
	second := seedRental(t, srv, hyperbolic.RentalStatusRunning)
	cmd := NewTerminateCmd()
	if got := runCompute(t.Context(), cmd, first, "--yes"); got.err != nil {
		t.Fatal(got.err)
	}
	for _, invalid := range [][]string{nil, {"--yes"}, {second, "--yes", "--unknown"}, {" ", "--yes"}} {
		if invalid != nil {
			if got := runCompute(t.Context(), cmd, invalid...); got.err == nil {
				t.Fatalf("terminate %q unexpectedly succeeded", invalid)
			}
		}
		got := runCompute(t.Context(), cmd, second)
		if got.err == nil || !strings.Contains(got.err.Error(), "pass --yes") {
			t.Fatalf("after %q, terminate without confirmation = %+v", invalid, got)
		}
	}
	if n := srv.Requests(http.MethodPost, hyperbolictest.PathTerminate); n != 1 {
		t.Fatalf("sent %d termination requests; only the first was confirmed", n)
	}
}

func TestTerminateAsks(t *testing.T) {
	srv := newRentalServer(t)
	id := seedRental(t, srv, hyperbolic.RentalStatusRunning)
	var asked string
	answer := func(title string) error {
		asked = title
		return errors.New("cancelled")
	}
	got := runCompute(t.Context(), newTerminateCmd(&terminateCommander{confirm: answer}), id)
	if got.err == nil || !strings.Contains(got.err.Error(), "nothing was terminated") {
		t.Fatalf("declined termination = %v", got.err)
	}
	for _, want := range []string{"Terminate machine " + id, "1x h100 in us-central-1, labelled notebook, $2.75/hr on-demand", "delete its local disk"} {
		if !strings.Contains(asked, want) {
			t.Errorf("question = %q; want %q", asked, want)
		}
	}
	if srv.Requests(http.MethodPost, hyperbolictest.PathTerminate) != 0 {
		t.Fatal("terminated after the answer was no")
	}

	cmd := newTerminateCmd(&terminateCommander{confirm: func(string) error { return nil }})
	if got := runCompute(t.Context(), cmd, id); got.err != nil {
		t.Fatal(got.err)
	}
	if len(srv.ActiveRentals()) != 0 {
		t.Error("rental was not terminated after the answer was yes")
	}
}

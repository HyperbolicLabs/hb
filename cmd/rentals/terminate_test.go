package rentals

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
	srv := newServer(t)
	id := rent(t, srv, hyperbolic.RentalStatusRunning)
	got := run(context.Background(), NewTerminateCmd(), id, "--yes")
	if got.err != nil || !strings.Contains(got.stdout, "Termination requested for rental "+id) {
		t.Fatalf("terminate = %+v", got)
	}
	if len(srv.ActiveRentals()) != 0 {
		t.Error("rental was not terminated")
	}

	got = run(context.Background(), NewTerminateCmd(), id, "--yes")
	if got.err == nil || !strings.Contains(got.err.Error(), "has already ended") {
		t.Errorf("second terminate = %v", got.err)
	}
}

func TestTerminateRequiresConfirmation(t *testing.T) {
	srv := newServer(t)
	id := rent(t, srv, hyperbolic.RentalStatusRunning)
	for _, args := range [][]string{{id}, {id, "--json"}} {
		got := run(t.Context(), NewTerminateCmd(), args...)
		if got.err == nil || !strings.Contains(got.err.Error(), "pass --yes") {
			t.Fatalf("terminate %v = %v", args, got.err)
		}
	}
	if srv.Requests(http.MethodGet, "/v2/on-demand/rental") != 0 || len(srv.ActiveRentals()) != 1 {
		t.Error("terminate acted before refusing")
	}
	got := run(t.Context(), NewTerminateCmd(), id, "--yes", "--json")
	if got.err != nil || !json.Valid([]byte(got.stdout)) || len(srv.ActiveRentals()) != 0 {
		t.Fatalf("terminate --json --yes = %+v", got)
	}
}

func TestTerminateAsks(t *testing.T) {
	srv := newServer(t)
	id := rent(t, srv, hyperbolic.RentalStatusRunning)
	var asked string
	answer := func(title string) error {
		asked = title
		return errors.New("cancelled")
	}
	got := run(t.Context(), newTerminateCmd(&terminateCommander{confirm: answer}), id)
	if got.err == nil || !strings.Contains(got.err.Error(), "nothing was terminated") {
		t.Fatalf("declined termination = %v", got.err)
	}
	for _, want := range []string{id, "1x h100 in us-central-1, labelled notebook, $2.75/hr on-demand", "delete its local disk"} {
		if !strings.Contains(asked, want) {
			t.Errorf("question = %q; want %q", asked, want)
		}
	}
	if srv.Requests(http.MethodPost, hyperbolictest.PathTerminate) != 0 {
		t.Fatal("terminated after the answer was no")
	}

	cmd := newTerminateCmd(&terminateCommander{confirm: func(string) error { return nil }})
	if got := run(t.Context(), cmd, id); got.err != nil {
		t.Fatal(got.err)
	}
	if len(srv.ActiveRentals()) != 0 {
		t.Error("rental was not terminated after the answer was yes")
	}
}

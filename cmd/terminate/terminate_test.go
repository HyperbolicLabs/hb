package terminate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"

	"github.com/HyperbolicLabs/hb/internal/rentalcmd/rentaltest"
)

func TestTerminateWithYes(t *testing.T) {
	srv := rentaltest.NewServer(t)
	id := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning)
	got := rentaltest.Run(context.Background(), NewTerminateCmd(), id, "--yes")
	if got.Err != nil || !strings.Contains(got.Stdout, "Termination requested for rental "+id) {
		t.Fatalf("terminate = %+v", got)
	}
	if len(srv.ActiveRentals()) != 0 {
		t.Error("rental was not terminated")
	}

	got = rentaltest.Run(context.Background(), NewTerminateCmd(), id, "--yes")
	if got.Err == nil || !strings.Contains(got.Err.Error(), "has already ended") {
		t.Errorf("second terminate = %v", got.Err)
	}
}

func TestTerminateRequiresConfirmation(t *testing.T) {
	srv := rentaltest.NewServer(t)
	id := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning)
	for _, args := range [][]string{{id}, {id, "--json"}} {
		got := rentaltest.Run(t.Context(), NewTerminateCmd(), args...)
		if got.Err == nil || !strings.Contains(got.Err.Error(), "pass --yes") {
			t.Fatalf("terminate %v = %v", args, got.Err)
		}
	}
	if srv.Requests(http.MethodGet, "/v2/on-demand/rental") != 0 || len(srv.ActiveRentals()) != 1 {
		t.Error("terminate acted before refusing")
	}
	got := rentaltest.Run(t.Context(), NewTerminateCmd(), id, "--yes", "--json")
	if got.Err != nil || !json.Valid([]byte(got.Stdout)) || len(srv.ActiveRentals()) != 0 {
		t.Fatalf("terminate --json --yes = %+v", got)
	}
}

func TestTerminateDoesNotReuseConfirmation(t *testing.T) {
	srv := rentaltest.NewServer(t)
	first := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning)
	second := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning)
	cmd := NewTerminateCmd()
	if got := rentaltest.Run(t.Context(), cmd, first, "--yes"); got.Err != nil {
		t.Fatal(got.Err)
	}
	for _, invalid := range [][]string{nil, {"--yes"}, {second, "--yes", "--unknown"}, {" ", "--yes"}} {
		if invalid != nil {
			if got := rentaltest.Run(t.Context(), cmd, invalid...); got.Err == nil {
				t.Fatalf("terminate %q unexpectedly succeeded", invalid)
			}
		}
		got := rentaltest.Run(t.Context(), cmd, second)
		if got.Err == nil || !strings.Contains(got.Err.Error(), "pass --yes") {
			t.Fatalf("after %q, terminate without confirmation = %+v", invalid, got)
		}
	}
	if n := srv.Requests(http.MethodPost, hyperbolictest.PathTerminate); n != 1 {
		t.Fatalf("sent %d termination requests; only the first was confirmed", n)
	}
}

func TestTerminateAsks(t *testing.T) {
	srv := rentaltest.NewServer(t)
	id := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning)
	var asked string
	answer := func(title string) error {
		asked = title
		return errors.New("cancelled")
	}
	got := rentaltest.Run(t.Context(), newTerminateCmd(&terminateCommander{confirm: answer}), id)
	if got.Err == nil || !strings.Contains(got.Err.Error(), "nothing was terminated") {
		t.Fatalf("declined termination = %v", got.Err)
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
	if got := rentaltest.Run(t.Context(), cmd, id); got.Err != nil {
		t.Fatal(got.Err)
	}
	if len(srv.ActiveRentals()) != 0 {
		t.Error("rental was not terminated after the answer was yes")
	}
}

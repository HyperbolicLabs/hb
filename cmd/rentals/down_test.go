package rentals

import (
	"context"
	"net/http"
	"strings"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
)

func TestDownWithYes(t *testing.T) {
	srv := newServer(t)
	id := rent(t, srv, hyperbolic.RentalStatusRunning)
	got := run(context.Background(), newDownCmd(&downCommander{}), id, "--yes")
	if got.err != nil || !strings.Contains(got.stdout, "Terminating rental "+id) {
		t.Fatalf("down = %+v", got)
	}
	if len(srv.ActiveRentals()) != 0 {
		t.Error("rental was not terminated")
	}

	got = run(context.Background(), newDownCmd(&downCommander{}), id, "--yes")
	if got.err == nil || !strings.Contains(got.err.Error(), "has already ended") {
		t.Errorf("second down = %v", got.err)
	}
}

func TestDownRefusesWithoutATerminalOrYes(t *testing.T) {
	srv := newServer(t)
	id := rent(t, srv, hyperbolic.RentalStatusRunning)
	got := run(context.Background(), newDownCmd(&downCommander{}), id)
	if got.err == nil || !strings.Contains(got.err.Error(), "pass --yes") {
		t.Fatalf("down = %v", got.err)
	}
	if srv.Requests(http.MethodGet, "/v2/on-demand/rental") != 0 || len(srv.ActiveRentals()) != 1 {
		t.Error("down acted before refusing")
	}
}

func TestDownAsks(t *testing.T) {
	srv := newServer(t)
	id := rent(t, srv, hyperbolic.RentalStatusRunning)
	var asked string
	answer := func(ok bool) func(string) (bool, error) {
		return func(title string) (bool, error) { asked = title; return ok, nil }
	}

	got := run(context.Background(), newDownCmd(&downCommander{confirm: answer(false)}), id)
	if got.err == nil || !strings.Contains(got.err.Error(), "nothing was terminated") {
		t.Fatalf("declined down = %v", got.err)
	}
	if !strings.Contains(asked, "1x h100 in us-central-1, labelled notebook, $2.75/hr on-demand") {
		t.Errorf("question = %q", asked)
	}
	if srv.Requests(http.MethodPost, hyperbolictest.PathTerminate) != 0 {
		t.Fatal("terminated after the answer was no")
	}

	if got := run(context.Background(), newDownCmd(&downCommander{confirm: answer(true)}), id); got.err != nil {
		t.Fatal(got.err)
	}
	if len(srv.ActiveRentals()) != 0 {
		t.Error("rental was not terminated after the answer was yes")
	}
}

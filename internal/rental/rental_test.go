package rental

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
)

func create(t *testing.T, srv *hyperbolictest.Server, client *hyperbolic.Client, gpus int) string {
	t.Helper()
	r, err := client.Rentals.Create(context.Background(), hyperbolic.CreateRentalParams{
		RentalType: hyperbolic.RentalTypeVirtualMachine,
		GPUType:    hyperbolic.Ptr("h100"),
		GPUCount:   gpus,
	})
	if err != nil {
		t.Fatal(err)
	}
	return r.RentalID
}

func TestGetAndActive(t *testing.T) {
	ctx := context.Background()
	srv := hyperbolictest.NewServer(t)
	client := srv.Client(t)
	id := create(t, srv, client, 1)

	r, err := Get(ctx, client, id)
	if err != nil || r.RentalID != id || r.Status != hyperbolic.RentalStatusPending {
		t.Fatalf("Get() = %+v, %v", r, err)
	}
	all, err := Active(ctx, client)
	if err != nil || len(all) != 1 {
		t.Fatalf("Active() = %d machines, %v", len(all), err)
	}

	srv.TerminateExternally(id)
	if _, err := Get(ctx, client, id); !errors.Is(err, ErrEnded) || !strings.Contains(err.Error(), "machine has ended") {
		t.Errorf("Get(ended) = %v, want ErrEnded with a machine message", err)
	}
	const hint = "no machine \"rnt_missing\"; run `hb compute ls` to see your active machines"
	if _, err := Get(ctx, client, "rnt_missing"); !hyperbolic.IsNotFound(err) || !strings.Contains(err.Error(), hint) {
		t.Errorf("Get(missing) = %v; want a not-found error with %q", err, hint)
	}
	all, err = Active(ctx, client)
	if err != nil || len(all) != 0 || all == nil {
		t.Errorf("Active() after ending = %#v, %v; want an empty list", all, err)
	}
}

func TestValidateID(t *testing.T) {
	for _, id := range []string{"", "has space", "has\nnewline"} {
		if err := ValidateID(id); err == nil || err.Error() != "provide a machine ID from `hb compute ls`" {
			t.Errorf("ValidateID(%q) = %v; want a machine ID hint", id, err)
		}
	}
	if err := ValidateID("rnt_1"); err != nil {
		t.Errorf("ValidateID(rnt_1) = %v", err)
	}
}

func TestCurrentTermReadsSpot(t *testing.T) {
	// The SDK's union has no spot variant, which is why CurrentTerm reads raw JSON.
	var term hyperbolic.RentalTerm
	if err := json.Unmarshal([]byte(`{"termType":"spot","costPerHour":1032,"effectiveAt":"2026-12-10T00:00:00Z"}`), &term); err != nil {
		t.Fatal(err)
	}
	got, err := CurrentTerm(term)
	if err != nil || got.Type != "spot" || !got.HasHourlyRate || got.CostPerHourCents != 1032 {
		t.Fatalf("CurrentTerm() = %+v, %v", got, err)
	}
}

func TestCurrentTermDistinguishesMissingRateFromZero(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		hasRate bool
	}{
		{`{"termType":"on-demand"}`, false},
		{`{"termType":"on-demand","costPerHour":null}`, false},
		{`{"termType":"on-demand","costPerHour":0}`, true},
	} {
		var term hyperbolic.RentalTerm
		if err := json.Unmarshal([]byte(tc.raw), &term); err != nil {
			t.Fatal(err)
		}
		got, err := CurrentTerm(term)
		if err != nil || got.Type != "on-demand" || got.HasHourlyRate != tc.hasRate {
			t.Errorf("CurrentTerm(%s) = %+v, %v", tc.raw, got, err)
		}
	}
}

func TestEndpoint(t *testing.T) {
	ctx := context.Background()
	srv := hyperbolictest.NewServer(t)
	client := srv.Client(t)
	id := create(t, srv, client, 8)

	pending, _ := Get(ctx, client, id)
	if _, err := Endpoint(pending, 0); err == nil || !strings.Contains(err.Error(), "machine "+id+" is Pending") {
		t.Errorf("Endpoint(pending) = %v", err)
	}
	srv.SetRentalStatus(id, hyperbolic.RentalStatusRunning)
	running, _ := Get(ctx, client, id)
	ep, err := Endpoint(running, 0)
	if err != nil || ep.Host == "" || ep.User == "" {
		t.Fatalf("Endpoint() = %+v, %v", ep, err)
	}
	if _, err := Endpoint(running, 1); err == nil || !strings.Contains(err.Error(), "--node must be 0 to 0") {
		t.Errorf("Endpoint(node 1 of 1) = %v", err)
	}
}

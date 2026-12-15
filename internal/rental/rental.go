// Package rental reads rentals through the SDK for the hb rentals commands.
package rental

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
)

// ErrEnded matches the error Get returns for a rental that has been terminated.
var ErrEnded = errors.New("rental has ended")

// Active lists every active rental, reading all pages.
func Active(ctx context.Context, client *hyperbolic.Client) ([]hyperbolic.RentalWithStatus, error) {
	rentals := []hyperbolic.RentalWithStatus{}
	for r, err := range client.Rentals.ListActiveAll(ctx, hyperbolic.ListActiveRentalsParams{}) {
		if err != nil {
			return nil, fmt.Errorf("active rentals: %w", err)
		}
		rentals = append(rentals, r)
	}
	return rentals, nil
}

// ValidateID accepts opaque rental IDs, but not blanks or control characters.
func ValidateID(id string) error {
	if id == "" || strings.ContainsFunc(id, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return errors.New("provide a rental ID from `hb status`")
	}
	return nil
}

// Lookup returns the SDK's raw-backed union for an active or ended rental.
func Lookup(ctx context.Context, client *hyperbolic.Client, id string) (*hyperbolic.RentalLookup, error) {
	lookup, err := client.Rentals.Get(ctx, hyperbolic.GetRentalParams{RentalID: id})
	if hyperbolic.IsNotFound(err) {
		return nil, fmt.Errorf("no rental %q; run `hb status` to see your active rentals: %w", id, err)
	}
	if err != nil {
		return nil, fmt.Errorf("rental %q: %w", id, err)
	}
	return lookup, nil
}

// Get returns an active rental. An ended one is an error matching ErrEnded.
func Get(ctx context.Context, client *hyperbolic.Client, id string) (hyperbolic.RentalWithStatus, error) {
	var none hyperbolic.RentalWithStatus
	lookup, err := Lookup(ctx, client, id)
	if err != nil {
		return none, err
	}
	state, err := lookup.Discriminator()
	if err != nil {
		return none, fmt.Errorf("rental %s: %w", id, err)
	}
	switch state {
	case "active":
		active, err := lookup.AsActiveRentalLookup()
		if err != nil {
			return none, fmt.Errorf("rental %s: %w", id, err)
		}
		return active.Rental, nil
	case "terminated":
		return none, fmt.Errorf("rental %s: %w", id, ErrEnded)
	default:
		return none, fmt.Errorf("rental %s: API sent a lookup state this CLI does not understand: %q", id, state)
	}
}

// Term is the part of a rental's current term the CLI shows.
type Term struct {
	Type             string
	CostPerHourCents float64
	HasHourlyRate    bool
}

// CurrentTerm reads the raw term JSON until hyperbolic-go#34 adds SpotTerm.
func CurrentTerm(term hyperbolic.RentalTerm) (Term, error) {
	var fields struct {
		Type             string   `json:"termType"`
		CostPerHourCents *float64 `json:"costPerHour"`
	}
	data, err := json.Marshal(term)
	if err != nil {
		return Term{}, err
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return Term{}, err
	}
	t := Term{Type: fields.Type}
	if fields.CostPerHourCents != nil {
		t.CostPerHourCents, t.HasHourlyRate = *fields.CostPerHourCents, true
	}
	return t, nil
}

// Endpoint returns where to reach node over SSH, counting nodes from 0.
func Endpoint(r hyperbolic.RentalWithStatus, node int) (hyperbolic.SSHEndpoint, error) {
	var none hyperbolic.SSHEndpoint
	if r.Status != hyperbolic.RentalStatusRunning {
		return none, fmt.Errorf("rental %s is %s; it accepts SSH once it is Running", r.RentalID, r.Status)
	}
	switch n := len(r.SSHEndpoints); {
	case n == 0:
		return none, fmt.Errorf("rental %s has no SSH endpoint yet", r.RentalID)
	case node < 0 || node >= n:
		return none, fmt.Errorf("rental %s has %d node(s), so --node must be 0 to %d", r.RentalID, n, n-1)
	}
	return r.SSHEndpoints[node], nil
}

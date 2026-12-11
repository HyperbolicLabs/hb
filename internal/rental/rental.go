// Package rental reads rentals through the SDK for the hb rentals commands.
package rental

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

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

// Get returns the active rental with this id. A rental that has ended is an
// error matching ErrEnded, because nothing can be done on it.
func Get(ctx context.Context, client *hyperbolic.Client, id string) (hyperbolic.RentalWithStatus, error) {
	var none hyperbolic.RentalWithStatus
	lookup, err := client.Rentals.Get(ctx, hyperbolic.GetRentalParams{RentalID: id})
	if hyperbolic.IsNotFound(err) {
		return none, fmt.Errorf("no rental %s; run `hb rentals ls` to see yours", id)
	}
	if err != nil {
		return none, fmt.Errorf("rental %s: %w", id, err)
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
	Type string `json:"termType"`
	// CostPerHourCents is what the rental costs an hour, in cents.
	CostPerHourCents float64 `json:"costPerHour"`
}

// CurrentTerm reads the term type and price. The SDK's term union has no
// spot variant yet, so this reads the raw JSON rather than the typed variants.
func CurrentTerm(term hyperbolic.RentalTerm) (Term, error) {
	var t Term
	data, err := json.Marshal(term)
	if err != nil {
		return t, err
	}
	err = json.Unmarshal(data, &t)
	return t, err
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

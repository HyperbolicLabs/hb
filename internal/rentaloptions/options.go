// Package rentaloptions projects SDK rental options for CLI filtering and display.
package rentaloptions

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
)

// RentalOption is one GPU configuration the API offers to rent. Pointer
// fields are ones the API leaves out when it has nothing to report.
type RentalOption struct {
	Enabled              bool     `json:"enabled"`
	CostPerHourCents     float64  `json:"costPerHourCents"`
	Region               string   `json:"region"`
	GPUType              string   `json:"gpuType"`
	GPUCount             int      `json:"gpuCount"`
	MachineType          string   `json:"machineType"`
	ConnectionType       string   `json:"connectionType,omitempty"`
	TotalAvailable       *int     `json:"totalAvailable,omitempty"`
	SpotOnly             bool     `json:"spotOnly,omitempty"`
	SupportsSpot         bool     `json:"supportsSpot,omitempty"`
	SpotCostPerHourCents *float64 `json:"spotCostPerHourCents,omitempty"`
	SpotAvailable        *int     `json:"spotAvailable,omitempty"`
	SpotNoticeSeconds    *int     `json:"spotNoticeSeconds,omitempty"`

	// raw is the option as the API sent it, so that --json output keeps
	// fields this struct does not model.
	raw json.RawMessage
}

// UnmarshalJSON decodes the modelled fields and remembers the original.
func (o *RentalOption) UnmarshalJSON(data []byte) error {
	type plain RentalOption // drops the methods, which would otherwise recurse
	if err := json.Unmarshal(data, (*plain)(o)); err != nil {
		return err
	}
	o.raw = slices.Clone(data)
	return nil
}

// MarshalJSON returns the option as the API sent it, when it came from the API.
func (o RentalOption) MarshalJSON() ([]byte, error) {
	if o.raw != nil {
		return o.raw, nil
	}
	type plain RentalOption
	return json.Marshal(plain(o))
}

// NodeCount returns the rental's node count, or zero if the option does not
// provide enough information. Some providers describe identical nodes with
// a single spec even for multi-node rentals.
func (o RentalOption) NodeCount() int {
	var specs struct {
		Nodes []struct {
			GPUCount int `json:"gpuCount"`
		} `json:"nodes"`
	}
	if len(o.raw) == 0 || json.Unmarshal(o.raw, &specs) != nil || len(specs.Nodes) == 0 {
		return 0
	}
	if len(specs.Nodes) == 1 {
		if perNode := specs.Nodes[0].GPUCount; perNode > 0 && o.GPUCount%perNode == 0 {
			return o.GPUCount / perNode
		}
		return 0
	}
	remaining := o.GPUCount
	for _, node := range specs.Nodes {
		if node.GPUCount <= 0 || node.GPUCount > remaining {
			return 0
		}
		remaining -= node.GPUCount
	}
	if remaining == 0 {
		return len(specs.Nodes)
	}
	return 0
}

// HasSpotCapacity reports whether there is spot capacity for one rental,
// whether or not this caller is allowed to rent it. A reported GPU count
// decides it; without one, the API saying the option supports spot is trusted.
func (o RentalOption) HasSpotCapacity() bool {
	if o.SpotAvailable != nil {
		return *o.SpotAvailable >= o.GPUCount
	}
	return o.SupportsSpot
}

// Key identifies the option across polls.
func (o RentalOption) Key() string {
	return strings.Join([]string{o.GPUType, strconv.Itoa(o.GPUCount), o.Region, o.MachineType, o.ConnectionType}, "|")
}

// List reads rental options through the SDK and builds their CLI projection.
func List(ctx context.Context, client *hyperbolic.Client) ([]RentalOption, error) {
	raw, err := client.Rentals.Options(ctx)
	if err != nil {
		return nil, fmt.Errorf("rental options: %w", err)
	}
	options := make([]RentalOption, 0, len(raw))
	for _, option := range raw {
		// The SDK union preserves unknown fields. Its typed variants do not yet
		// expose supportsSpot or spotCostPerHourCents, so project from that raw
		// representation and retain it for lossless --json output.
		data, err := json.Marshal(option)
		if err != nil {
			return nil, fmt.Errorf("rental option: %w", err)
		}
		var projected RentalOption
		if err := json.Unmarshal(data, &projected); err != nil {
			return nil, fmt.Errorf("rental option: %w", err)
		}
		if projected.GPUType == "" || projected.GPUCount < 1 {
			return nil, fmt.Errorf("rental options: API sent a response this CLI does not understand")
		}
		options = append(options, projected)
	}
	return options, nil
}

// Filter narrows a list of rental options. Zero fields match everything.
type Filter struct {
	GPU         string // case-insensitive substring of the GPU type
	Region      string // exact region, ignoring case
	Count       int
	MinCount    int
	MachineType string // exact API machine type
	SpotOnly    bool   // only options with spot capacity, regardless of eligibility
}

// Apply returns the matching options, sorted by GPU type, GPU count and region.
func (f Filter) Apply(options []RentalOption) []RentalOption {
	gpu := strings.ToLower(f.GPU)
	matched := make([]RentalOption, 0, len(options))
	for _, o := range options {
		switch {
		case !strings.Contains(strings.ToLower(o.GPUType), gpu),
			f.Region != "" && !strings.EqualFold(o.Region, f.Region),
			f.Count != 0 && o.GPUCount != f.Count,
			o.GPUCount < f.MinCount,
			f.MachineType != "" && o.MachineType != f.MachineType,
			f.SpotOnly && !o.HasSpotCapacity():
			continue
		}
		matched = append(matched, o)
	}
	slices.SortStableFunc(matched, func(a, b RentalOption) int {
		return cmp.Or(
			cmp.Compare(a.GPUType, b.GPUType),
			cmp.Compare(a.GPUCount, b.GPUCount),
			cmp.Compare(a.Region, b.Region),
		)
	})
	return matched
}

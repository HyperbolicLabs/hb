package compute

import (
	"context"
	"fmt"
	"io"

	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
)

func (c *discoverCommander) freshMatches(options []rentaloptions.RentalOption) []rentaloptions.RentalOption {
	current := make(map[string]struct{}, len(options))
	var fresh []rentaloptions.RentalOption
	for _, o := range options {
		if !c.query.filter.SpotOnly && !discoverRentableOnDemand(o) {
			continue
		}
		key := o.Key()
		if _, duplicate := current[key]; duplicate {
			continue
		}
		current[key] = struct{}{}
		if _, alreadySeen := c.seen[key]; !alreadySeen {
			fresh = append(fresh, o)
		}
	}
	c.seen = current
	return fresh
}

func (c *discoverCommander) announce(ctx context.Context, errw io.Writer, fresh []rentaloptions.RentalOption) {
	label := "On-demand GPUs available"
	if c.query.filter.SpotOnly {
		label = "Spot capacity"
	}
	message := describeDiscoverMatches(fresh, c.query.filter.SpotOnly)
	if c.send(ctx, "Hyperbolic: "+label, message) == nil {
		return
	}
	if !c.warned {
		c.warned = true
		_, _ = fmt.Fprintln(errw, "Desktop notifications are not available here (they need osascript on macOS or notify-send on Linux). Ringing the terminal bell instead.")
	}
	_, _ = fmt.Fprintf(errw, "\a%s: %s\n", label, message)
}

func describeDiscoverMatches(options []rentaloptions.RentalOption, spot bool) string {
	first := options[0]
	text := fmt.Sprintf("%dx %s in %s", first.GPUCount, first.GPUType, first.Region)
	switch {
	case !spot:
		text += fmt.Sprintf(" at %s/hr", discoverDollars(first.CostPerHourCents))
	case discoverRentableOnSpot(first):
		text += fmt.Sprintf(" at %s/hr", discoverDollars(*first.SpotCostPerHourCents))
	default:
		text += " (reported capacity only)"
	}
	if rest := len(options) - 1; rest > 0 {
		text += fmt.Sprintf(", and %d more", rest)
	}
	return text
}

package gpus

import (
	"context"
	"fmt"
	"slices"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/notify"
	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const (
	notificationTitle = "Hyperbolic spot available"
	terminalBell      = "\a"
)

// NewSpotCmd creates the command that watches for spot capacity.
func NewSpotCmd() *naja.Command {
	return newSpotCmd(notify.Send)
}

// newSpotCmd takes the notifier so tests can record what would be sent.
func newSpotCmd(send func(ctx context.Context, title, message string) error) *naja.Command {
	var (
		q        query
		once     bool
		noNotify bool
	)
	cmd := &naja.Command{
		Use:   "spot",
		Short: "Watch for spot capacity and send a desktop notification when it appears",
		Long: `Watch for spot capacity and send a desktop notification when it appears.

hb spot polls until you press Ctrl+C. It notifies once for what is there
when it starts, then again only when an option comes back after being gone.

Notifications use osascript on macOS and notify-send on Linux. Anywhere
else, or when that fails, hb rings the terminal bell and prints the match.`,
		Example: `  hb spot --gpu rtx --min-count 8 --interval 1m
  hb spot --once`,
		Args: naja.NoArgs,
		RunE: func(cmd *naja.Command, _ []string) error {
			if err := q.prepare(cmd); err != nil {
				return err
			}
			out, errw := cmd.OutOrStdout(), cmd.ErrOrStderr()
			seen := map[string]bool{}
			warned := false

			check := func(ctx context.Context) error {
				options, err := q.fetch(ctx)
				if err != nil {
					return err
				}
				options = slices.DeleteFunc(options, func(o rentaloptions.RentalOption) bool { return !o.HasSpotCapacity() })

				var fresh []rentaloptions.RentalOption
				current := make(map[string]bool, len(options))
				for _, o := range options {
					current[o.Key()] = true
					if !seen[o.Key()] {
						fresh = append(fresh, o)
					}
				}
				seen = current

				if q.json {
					err = printJSON(out, options, !once)
				} else {
					body := q.renderSpot(options)
					if !once {
						body = q.watchHeader(out) + "\n\n" + body
					}
					err = println(out, body)
				}
				if err != nil || noNotify || len(fresh) == 0 {
					return err
				}

				message := describe(fresh)
				if send(ctx, notificationTitle, message) == nil {
					return nil
				}
				if !warned {
					warned = true
					_, _ = fmt.Fprintln(errw, "Desktop notifications are not available here (they need osascript on macOS or notify-send on Linux). Ringing the terminal bell instead.")
				}
				_, _ = fmt.Fprintf(errw, "%sSpot available: %s\n", terminalBell, message)
				return nil
			}

			if once {
				return check(cmd.Context())
			}
			return poll(cmd.Context(), q.interval, errw, check)
		},
	}
	q.addFlags(cmd)
	cmd.Flags().NewVar(&once, "once", false, "check once and exit, instead of polling until Ctrl+C")
	cmd.Flags().NewVar(&noNotify, "no-notify", false, "do not send desktop notifications")
	return cmd
}

// describe names the first new option and counts the rest.
func describe(options []rentaloptions.RentalOption) string {
	first := options[0]
	text := fmt.Sprintf("%dx %s in %s", first.GPUCount, first.GPUType, first.Region)
	if first.SupportsSpot && first.SpotCostPerHourCents != nil {
		text += fmt.Sprintf(" at %s/hr", dollars(*first.SpotCostPerHourCents))
	}
	if rest := len(options) - 1; rest > 0 {
		text += fmt.Sprintf(", and %d more", rest)
	}
	return text
}

func (q *query) renderSpot(options []rentaloptions.RentalOption) string {
	if len(options) == 0 {
		return "No matching spot capacity right now."
	}
	table := spotTable(options, q.styled)
	if slices.ContainsFunc(options, func(o rentaloptions.RentalOption) bool { return o.SupportsSpot }) {
		return table
	}
	hint := "Spot prices, and renting on spot, need an API key from an account with spot rentals: " + keyHint + "."
	if q.hasKey {
		hint = "This account does not have spot rentals, so prices are hidden and this capacity cannot be rented with this key."
	}
	return table + "\n\n" + ui.Paint(hint, ui.Muted)
}

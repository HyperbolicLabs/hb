package gpus

import (
	"context"
	"slices"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const keyHint = "run `hb key set`, or set HYPERBOLIC_API_KEY"

// NewGpusCmd creates the command that lists GPU configurations available to rent.
func NewGpusCmd() *naja.Command {
	var (
		q     query
		watch bool
	)
	cmd := &naja.Command{
		Use:   "gpus",
		Short: "Show GPU configurations available to rent, with prices",
		Long: `Show GPU configurations available to rent, with prices.

This needs no API key. Save one with hb key set to see spot prices and
spot capacity, if the account has spot rentals.

ON-DEMAND and SPOT show a GPU count where the provider reports one, and
"yes" where it only reports that the option is in stock. Only options the
API returns are shown, so a sold-out configuration can be missing.`,
		Example: `  hb gpus --gpu h100 --min-count 8
  hb gpus --json
  hb gpus --watch --interval 1m`,
		Args: naja.NoArgs,
		RunE: func(cmd *naja.Command, _ []string) error {
			if err := q.prepare(cmd); err != nil {
				return err
			}
			out := cmd.OutOrStdout()

			show := func(ctx context.Context) error {
				options, err := q.fetch(ctx)
				if err != nil {
					return err
				}
				if q.json {
					return printJSON(out, options, watch)
				}
				body := q.renderGpus(options)
				if watch {
					body = q.watchHeader(out) + "\n\n" + body
				}
				return println(out, body)
			}

			if !watch {
				return show(cmd.Context())
			}
			return poll(cmd.Context(), q.interval, cmd.ErrOrStderr(), show)
		},
	}
	q.addFlags(cmd)
	cmd.Flags().NewVar(&q.filter.SpotOnly, "spot", false, "only options offered on the spot term")
	cmd.Flags().NewVar(&watch, "watch", false, "keep polling and reprint on each poll")
	return cmd
}

func (q *query) renderGpus(options []rentaloptions.RentalOption) string {
	hasKey := q.hasKey
	if len(options) == 0 {
		if q.filter.SpotOnly && !hasKey {
			return "No spot options. Renting on spot needs an API key from an account with spot rentals: " + keyHint + "."
		}
		return "No matching GPU configurations are available right now."
	}

	table := gpusTable(options, q.styled)
	if slices.ContainsFunc(options, func(o rentaloptions.RentalOption) bool { return o.SupportsSpot }) {
		return table
	}
	hint := "Spot prices need an API key from an account with spot rentals: " + keyHint + "."
	if hasKey {
		hint = "No spot prices: this account does not have spot rentals, or nothing listed is offered on spot right now."
	}
	return table + "\n\n" + ui.Paint(hint, ui.Muted)
}

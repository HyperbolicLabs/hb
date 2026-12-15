package gpus

import (
	"context"
	"io"
	"slices"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const keyHint = "run `hb account key set`, or set HYPERBOLIC_API_KEY"

const gpusShortDesc = "Show GPU configurations available to rent, with prices"

const gpusLongDesc = `Show GPU configurations available to rent, with prices.

This needs no API key. Use hb account key set to see spot prices
and spot capacity if your account has spot rentals.

QUERY searches GPU model names, ignoring case. The overview shows the
largest rentable size and price per GPU-hour for each term. Use --count
to compare whole-rental hourly prices for an exact number of GPUs, and
--json to see every matching rental option.`

type gpusCommander struct {
	query query
	watch bool
}

// NewGpusCmd creates the command that lists GPU configurations available to rent.
func NewGpusCmd() *naja.Command {
	return newGpusCmd(&gpusCommander{})
}

func newGpusCmd(cmder *gpusCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "gpus [QUERY]",
		Short: gpusShortDesc,
		Long:  gpusLongDesc,
		Example: `  hb gpus rtx --min-count 8
  hb gpus h100 --count 2 --type vm
  hb gpus --json
  hb gpus --watch --interval 1m`,
		Args: naja.MaximumNArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error {
			return cmder.prepare(cmd, args)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.query.addFlags(cmd)
	cmd.Flags().NewVar(&cmder.query.filter.SpotOnly, "spot", false, "only options offered on the spot term")
	cmd.Flags().NewVar(&cmder.watch, "watch", false, "keep polling and reprint on each poll")
	return cmd
}

func (c *gpusCommander) prepare(cmd *naja.Command, args []string) error {
	return c.query.prepare(cmd, args)
}

func (c *gpusCommander) run(cmd *naja.Command) error {
	show := func(ctx context.Context) error {
		return c.show(ctx, cmd.OutOrStdout())
	}
	if !c.watch {
		return show(cmd.Context())
	}
	return poll(cmd.Context(), c.query.interval, cmd.ErrOrStderr(), show)
}

func (c *gpusCommander) show(ctx context.Context, out io.Writer) error {
	options, err := c.query.fetch(ctx)
	if err != nil {
		return err
	}
	if c.query.json {
		return printJSON(out, options, c.watch)
	}
	body := c.query.renderGpus(options)
	if c.watch {
		body = c.query.watchHeader(out) + "\n\n" + body
	}
	return println(out, body)
}

func (q *query) renderGpus(options []rentaloptions.RentalOption) string {
	hasKey := q.hasKey
	const noMatch = "No matching GPU configurations are available right now."
	if len(options) == 0 {
		if q.filter.SpotOnly && !hasKey {
			return "No spot options. Renting on spot needs an API key from an account with spot rentals: " + keyHint + "."
		}
		return noMatch
	}

	var table string
	if q.filter.Count > 0 {
		table = exactGpusTable(options, q.styled)
		if table == "" {
			return noMatch
		}
		table += "\n\nPrices are for the whole rental."
	} else {
		table = gpusTable(options, q.styled)
	}
	if slices.ContainsFunc(options, rentableOnSpot) {
		return table
	}
	hint := "Spot prices need an API key from an account with spot rentals: " + keyHint + "."
	if hasKey {
		hint = "No spot prices: this account does not have spot rentals, or nothing listed is offered on spot right now."
	}
	return table + "\n\n" + ui.Paint(hint, ui.Muted)
}

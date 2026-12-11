package gpus

import (
	"context"
	"io"
	"slices"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const keyHint = "run `hb key set`, or set HYPERBOLIC_API_KEY"

const gpusShortDesc = "Show GPU configurations available to rent, with prices"

const gpusLongDesc = `Show GPU configurations available to rent, with prices.

This needs no API key. Save one with hb key set to see spot prices and
spot capacity, if the account has spot rentals.

ON-DEMAND and SPOT show a GPU count where the provider reports one, and
"yes" where it only reports that the option is in stock. Only options the
API returns are shown, so a sold-out configuration can be missing.`

type gpusCommander struct {
	query query
	watch bool
}

// NewGpusCmd creates the command that lists GPU configurations available to rent.
func NewGpusCmd() *naja.Command {
	return newGpusCmd(&gpusCommander{})
}

func newGpusCmd(cmder *gpusCommander) *naja.Command {
	return newOptionsCmd(cmder, "gpus", true, `  hb gpus --gpu h100 --min-count 8
  hb gpus --json
  hb gpus --watch --interval 1m`)
}

// NewRentOptionsCmd creates the rental group's inventory command.
func NewRentOptionsCmd() *naja.Command {
	return newOptionsCmd(&gpusCommander{}, "options", false, `  hb rent options --gpu h100 --min-count 8
  hb rent options --output json
  hb rent options --watch --output ndjson`)
}

func newOptionsCmd(cmder *gpusCommander, name string, legacy bool, example string) *naja.Command {
	cmd := &naja.Command{
		Use:     name,
		Short:   gpusShortDesc,
		Long:    gpusLongDesc,
		Example: example,
		Args:    naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.query.addFlags(cmd, legacy)
	cmd.Flags().NewVar(&cmder.query.filter.SpotOnly, "spot", false, "only options offered on the spot term")
	cmd.Flags().NewVar(&cmder.watch, "watch", false, "keep polling and reprint on each poll")
	return cmd
}

func (c *gpusCommander) prepare(cmd *naja.Command) error {
	return c.query.prepare(cmd, c.watch)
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

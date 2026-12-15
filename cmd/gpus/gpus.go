package gpus

import (
	"context"
	"errors"
	"io"
	"slices"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/notify"
	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const keyHint = "run `hb account key set`, or set HYPERBOLIC_API_KEY"

const gpusShortDesc = "Find GPUs, compare prices, or watch availability"

const gpusLongDesc = `Find GPUs, compare prices, or watch availability.

Browse without an API key. Use hb account key set to see spot prices if
your account has spot rentals. --spot shows reported capacity even if you
cannot rent it, and the interruption notice when known.

QUERY searches GPU model names, ignoring case. The overview shows the
largest rentable size and price per GPU-hour for each term. Use --count
to compare whole-rental hourly prices for an exact number of GPUs, and
--json to see every matching rental option.

--watch polls until Ctrl+C. Add --notify to be alerted to new on-demand
matches, or combine it with --spot for alerts about spot capacity.`

type gpusCommander struct {
	query  query
	watch  bool
	notify bool
	send   func(context.Context, string, string) error
	seen   map[string]struct{}
	warned bool
}

// NewGpusCmd creates the command that lists GPU configurations available to rent.
func NewGpusCmd() *naja.Command {
	return newGpusCmd(&gpusCommander{})
}

func newGpusCmd(cmder *gpusCommander) *naja.Command {
	if cmder.send == nil {
		cmder.send = notify.Send
	}
	cmd := &naja.Command{
		Use:   "gpus [QUERY]",
		Short: gpusShortDesc,
		Long:  gpusLongDesc,
		Example: `  hb gpus rtx --min-count 8
  hb gpus h100 --count 2 --type vm
  hb gpus --json
  hb gpus h100 --spot --watch --notify --interval 1m`,
		Args:              naja.MaximumNArgs(1),
		ValidArgsFunction: naja.NoFileCompletions,
		PreRunE: func(cmd *naja.Command, args []string) error {
			return cmder.prepare(cmd, args)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.query.addFlags(cmd)
	_ = cmd.RegisterFlagCompletionFunc("type", naja.FixedCompletions([]string{"vm", "bare-metal"}, naja.ShellCompDirectiveNoFileComp))
	cmd.Flags().NewVar(&cmder.query.filter.SpotOnly, "spot", false, "show spot capacity instead of the overview")
	cmd.Flags().NewVar(&cmder.watch, "watch", false, "keep polling and reprint on each poll")
	cmd.Flags().NewVar(&cmder.notify, "notify", false, "alert when new matches appear (requires --watch)")
	return cmd
}

func (c *gpusCommander) prepare(cmd *naja.Command, args []string) error {
	if c.notify && !c.watch {
		return errors.New("--notify requires --watch")
	}
	c.seen = nil
	c.warned = false
	return c.query.prepare(cmd, args)
}

func (c *gpusCommander) run(cmd *naja.Command) error {
	show := func(ctx context.Context) error {
		return c.show(ctx, cmd.OutOrStdout(), cmd.ErrOrStderr())
	}
	if !c.watch {
		return show(cmd.Context())
	}
	return poll(cmd.Context(), c.query.interval, cmd.ErrOrStderr(), show)
}

func (c *gpusCommander) show(ctx context.Context, out, errw io.Writer) error {
	options, err := c.query.fetch(ctx)
	if err != nil {
		return err
	}
	if c.query.json {
		err = printJSON(out, options, c.watch)
	} else {
		body := c.query.renderGpus(options)
		if c.watch {
			body = c.query.watchHeader(out) + "\n\n" + body
		}
		err = println(out, body)
	}
	if err == nil && c.notify {
		if fresh := c.freshMatches(options); len(fresh) > 0 {
			c.announce(ctx, errw, fresh)
		}
	}
	return err
}

func (q *query) renderGpus(options []rentaloptions.RentalOption) string {
	if q.filter.SpotOnly {
		return q.renderSpot(options)
	}

	const noMatch = "No matching GPU configurations are available right now."
	if len(options) == 0 {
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
	if q.hasKey {
		hint = "No spot prices: this account does not have spot rentals, or nothing listed is offered on spot right now."
	}
	return table + "\n\n" + ui.Paint(hint, ui.Muted)
}

func (q *query) renderSpot(options []rentaloptions.RentalOption) string {
	if len(options) == 0 {
		return "No matching spot capacity right now."
	}
	table := spotTable(options, q.styled)
	if slices.ContainsFunc(options, rentableOnSpot) {
		return table
	}
	hint := "Spot prices, and renting on spot, need an API key from an account with spot rentals: " + keyHint + "."
	if q.hasKey {
		hint = "Reported capacity is not an offer this account can rent."
	}
	return table + "\n\n" + ui.Paint(hint, ui.Muted)
}

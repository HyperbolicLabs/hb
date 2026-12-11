package gpus

import (
	"context"
	"fmt"
	"io"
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

const spotShortDesc = "Watch for spot capacity and send a desktop notification when it appears"

const spotLongDesc = `Watch for spot capacity and send a desktop notification when it appears.

%s polls until you press Ctrl+C. It notifies once for what is there
when it starts, then again only when an option comes back after being gone.

Notifications use osascript on macOS and notify-send on Linux. Anywhere
else, or when that fails, hb rings the terminal bell and prints the match.`

type spotCommander struct {
	query    query
	once     bool
	noNotify bool
	send     func(context.Context, string, string) error
	seen     map[string]bool
	warned   bool
}

// NewSpotCmd creates the command that watches for spot capacity.
func NewSpotCmd() *naja.Command {
	return newSpotCmd(&spotCommander{send: notify.Send})
}

func newSpotCmd(cmder *spotCommander) *naja.Command {
	return newWatchCmd(cmder, "spot", "hb spot", true)
}

// NewRentWatchCmd creates the rental group's spot watch command.
func NewRentWatchCmd() *naja.Command {
	return newWatchCmd(&spotCommander{}, "watch", "hb rent watch", false)
}

func newWatchCmd(cmder *spotCommander, name, path string, legacy bool) *naja.Command {
	if cmder.send == nil {
		cmder.send = notify.Send
	}
	cmd := &naja.Command{
		Use:     name,
		Short:   spotShortDesc,
		Long:    fmt.Sprintf(spotLongDesc, path),
		Example: fmt.Sprintf("  %[1]s --gpu rtx --min-count 8 --interval 1m\n  %[1]s --once", path),
		Args:    naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.query.addFlags(cmd, legacy)
	cmd.Flags().NewVar(&cmder.once, "once", false, "check once and exit, instead of polling until Ctrl+C")
	cmd.Flags().NewVar(&cmder.noNotify, "no-notify", false, "do not send desktop notifications")
	return cmd
}

func (c *spotCommander) prepare(cmd *naja.Command) error {
	if err := c.query.prepare(cmd, !c.once); err != nil {
		return err
	}
	// Notification history belongs to one execution, even if a caller reuses
	// the constructed command in a test or another CLI.
	c.seen = make(map[string]bool)
	c.warned = false
	return nil
}

func (c *spotCommander) run(cmd *naja.Command) error {
	check := func(ctx context.Context) error {
		return c.check(ctx, cmd.OutOrStdout(), cmd.ErrOrStderr())
	}
	if c.once {
		return check(cmd.Context())
	}
	return poll(cmd.Context(), c.query.interval, cmd.ErrOrStderr(), check)
}

func (c *spotCommander) check(ctx context.Context, out, errw io.Writer) error {
	options, err := c.query.fetch(ctx)
	if err != nil {
		return err
	}
	options = slices.DeleteFunc(options, func(o rentaloptions.RentalOption) bool { return !o.HasSpotCapacity() })

	var fresh []rentaloptions.RentalOption
	current := make(map[string]bool, len(options))
	for _, o := range options {
		current[o.Key()] = true
		if !c.seen[o.Key()] {
			fresh = append(fresh, o)
		}
	}
	c.seen = current

	if c.query.json {
		err = printJSON(out, options, !c.once)
	} else {
		body := c.query.renderSpot(options)
		if !c.once {
			body = c.query.watchHeader(out) + "\n\n" + body
		}
		err = println(out, body)
	}
	if err != nil || c.noNotify || len(fresh) == 0 {
		return err
	}
	c.announce(ctx, errw, fresh)
	return nil
}

func (c *spotCommander) announce(ctx context.Context, errw io.Writer, fresh []rentaloptions.RentalOption) {
	message := describe(fresh)
	if c.send(ctx, notificationTitle, message) == nil {
		return
	}
	if !c.warned {
		c.warned = true
		_, _ = fmt.Fprintln(errw, "Desktop notifications are not available here (they need osascript on macOS or notify-send on Linux). Ringing the terminal bell instead.")
	}
	_, _ = fmt.Fprintf(errw, "%sSpot available: %s\n", terminalBell, message)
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

package rent

import (
	"fmt"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const reservationOptionsShort = "List available reservation terms"
const reservationOptionsLong = "List available reserved terms and their discounts. Pass --days to also check one specific term."

type reservationOptionsCommander struct {
	command.API
	days int
}

// NewReservationOptionsCmd creates the read-only reservation terms command.
func NewReservationOptionsCmd() *naja.Command {
	return newReservationOptionsCmd(&reservationOptionsCommander{})
}

func newReservationOptionsCmd(c *reservationOptionsCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "options", Short: reservationOptionsShort, Long: reservationOptionsLong, Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error { return c.prepare(cmd) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddFlags(cmd)
	cmd.Flags().NewVar(&c.days, "days", 0, "also check this specific term length")
	return cmd
}

func (c *reservationOptionsCommander) prepare(cmd *naja.Command) error {
	if cmd.Flags().Changed("days") {
		if err := validateDays(c.days); err != nil {
			return err
		}
	}
	return c.Prepare(cmd)
}

func (c *reservationOptionsCommander) run(cmd *naja.Command) error {
	var p hyperbolic.ListReserveOptionsParams
	if c.days != 0 {
		p.TermPeriodDays = &c.days
	}
	r, err := c.Client.Rentals.ReserveOptions(cmd.Context(), p)
	if err != nil {
		return command.APIError("list reservation terms", err)
	}
	if c.JSON() {
		return command.WriteJSON(cmd, r)
	}
	var out strings.Builder
	for _, o := range r.Options {
		_, _ = fmt.Fprintf(&out, "%d days: %g%% discount\n", o.TermPeriodDays, o.DiscountPercentage)
	}
	if r.RequestedOption != nil {
		_, _ = fmt.Fprintf(&out, "Requested %d days: %g%% discount\n", r.RequestedOption.TermPeriodDays, r.RequestedOption.DiscountPercentage)
	} else if c.days != 0 {
		_, _ = fmt.Fprintf(&out, "No term offered for %d days.\n", c.days)
	}
	if out.Len() == 0 {
		out.WriteString("No reservation terms available.\n")
	}
	_, err = fmt.Fprint(cmd.OutOrStdout(), out.String())
	return err
}

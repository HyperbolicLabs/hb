package rent

import (
	"errors"
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const reservationConvertShort = "Quote or convert an on-demand rental to reserved"
const reservationConvertLong = `Get a read-only quote with --quote. To buy without a prompt, supply --yes
and the exact --expected-total-price-cents shown in the quote. The purchase
will not proceed if the price changes.`

type reservationConvertCommander struct{ reservationPurchase }

// NewReservationConvertCmd creates the guarded on-demand conversion command.
func NewReservationConvertCmd() *naja.Command {
	return newReservationConvertCmd(&reservationConvertCommander{})
}

func newReservationConvertCmd(c *reservationConvertCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "convert RENTAL_ID", Short: reservationConvertShort, Long: reservationConvertLong, Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error { return c.prepare(cmd, args[0]) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.addFlags(cmd)
	return cmd
}

func (c *reservationConvertCommander) prepare(cmd *naja.Command, id string) error {
	return c.reservationPurchase.prepare(cmd, id)
}

func (c *reservationConvertCommander) run(cmd *naja.Command) error {
	ctx := cmd.Context()
	quote, err := c.Client.Rentals.ConversionQuote(ctx, hyperbolic.GetReservedConversionQuoteParams{RentalID: c.id, TermPeriodDays: &c.days})
	if err != nil {
		return command.APIError("get reservation conversion quote", err)
	}
	option := quote.RequestedOption
	if option == nil || option.TermPeriodDays != c.days {
		return errors.New("API did not quote the requested conversion term; check `hb rent reservation options`")
	}
	detail := fmt.Sprintf("Convert rental %q to reserved for %d days: %g USD cents. Estimated outstanding on-demand usage: %g USD cents.",
		c.id, c.days, option.TotalPriceCents, quote.EstimatedUsageTailCents)
	if c.quote {
		if c.JSON() {
			return command.WriteJSON(cmd, quote)
		}
		_, err := fmt.Fprintln(cmd.OutOrStdout(), detail)
		return err
	}
	cents, err := c.checkPrice(cmd, option.TotalPriceCents)
	if err != nil {
		return err
	}
	if err := command.Confirm(cmd, c.JSON(), c.yes, detail); err != nil {
		return err
	}
	r, err := c.Client.Rentals.ConvertToReserved(ctx, hyperbolic.ConvertRentalToReservedParams{
		RentalID: c.id, TermPeriodDays: c.days, ExpectedTotalPriceCents: cents,
	})
	if err == nil {
		err = checkAcknowledgement(c.id, r.RentalID)
	}
	if err != nil {
		return c.mutationError("convert rental to reserved", err)
	}
	if c.JSON() {
		return command.WriteJSON(cmd, r)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Rental %s reserved until %s; charged %g USD cents (on-demand usage: %g USD cents).\n",
		terminalText(c.id), utcTimestamp(r.ReservedUntil), r.AmountChargedCents, r.UsageTailCents)
	return err
}

package rent

import (
	"errors"
	"fmt"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const reservationExtendShort = "Quote or extend a reserved rental"
const reservationExtendLong = `Get a read-only quote with --quote. To buy without a prompt, supply --yes,
--expected-total-price-cents and --current-reserved-until from the quote.
Use the current reservation end, not the proposed new end.`

type reservationExtendCommander struct {
	reservationPurchase
	currentEndFlag string
	currentEnd     time.Time
}

// NewReservationExtendCmd creates the guarded reservation extension command.
func NewReservationExtendCmd() *naja.Command {
	return newReservationExtendCmd(&reservationExtendCommander{})
}

func newReservationExtendCmd(c *reservationExtendCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "extend RENTAL_ID", Short: reservationExtendShort, Long: reservationExtendLong, Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error { return c.prepare(cmd, args[0]) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.addFlags(cmd)
	cmd.Flags().NewVar(&c.currentEndFlag, "current-reserved-until", "", "quoted current reservation end in RFC3339 (required with --yes)")
	return cmd
}

func (c *reservationExtendCommander) prepare(cmd *naja.Command, id string) error {
	c.currentEnd = time.Time{}
	if c.quote && cmd.Flags().Changed("current-reserved-until") {
		return errors.New("--quote cannot be combined with --current-reserved-until")
	}
	if c.yes || cmd.Flags().Changed("current-reserved-until") {
		end, err := time.Parse(time.RFC3339Nano, c.currentEndFlag)
		if err != nil || end.IsZero() {
			return errors.New("--current-reserved-until must be the current end date from the quote in RFC3339")
		}
		c.currentEnd = end
	}
	return c.reservationPurchase.prepare(cmd, id)
}

func (c *reservationExtendCommander) run(cmd *naja.Command) error {
	ctx := cmd.Context()
	quote, err := c.Client.Rentals.ExtensionQuote(ctx, hyperbolic.GetReservationExtensionQuoteParams{RentalID: c.id, TermPeriodDays: &c.days})
	if err != nil {
		return command.APIError("get reservation extension quote", err)
	}
	option := quote.RequestedOption
	if option == nil || option.TermPeriodDays != c.days || quote.ReservedUntil.IsZero() || option.NewReservedUntil.IsZero() {
		return errors.New("API did not quote the requested extension term and both end dates")
	}
	detail := fmt.Sprintf("Extend rental %q by %d days: %g USD cents. Current end: %s; proposed new end: %s.",
		c.id, c.days, option.TotalPriceCents, utcTimestamp(quote.ReservedUntil), utcTimestamp(option.NewReservedUntil))
	if c.quote {
		if c.JSON() {
			return command.WriteJSON(cmd, quote)
		}
		_, err := fmt.Fprintln(cmd.OutOrStdout(), detail)
		return err
	}
	if !option.NewReservedUntil.After(quote.ReservedUntil) {
		return errors.New("quoted new reservation end does not follow the current end; no purchase was sent")
	}
	if !c.currentEnd.IsZero() && !c.currentEnd.Equal(quote.ReservedUntil) {
		return fmt.Errorf("reservation end changed: expected %s, now %s; no purchase was sent. Review a new --quote", utcTimestamp(c.currentEnd), utcTimestamp(quote.ReservedUntil))
	}
	cents, err := c.checkPrice(cmd, option.TotalPriceCents)
	if err != nil {
		return err
	}
	if err := command.Confirm(cmd, c.JSON(), c.yes, detail); err != nil {
		return err
	}
	r, err := c.Client.Rentals.ExtendReserved(ctx, hyperbolic.ExtendReservedRentalParams{
		RentalID: c.id, TermPeriodDays: c.days, ExpectedTotalPriceCents: cents, CurrentReservedUntil: quote.ReservedUntil,
	})
	if err == nil {
		err = checkAcknowledgement(c.id, r.RentalID)
	}
	if err != nil {
		return c.mutationError("extend reserved rental", err)
	}
	if c.JSON() {
		return command.WriteJSON(cmd, r)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Rental %s extended until %s; charged %g USD cents.\n",
		terminalText(c.id), utcTimestamp(r.ReservedUntil), r.AmountChargedCents)
	return err
}

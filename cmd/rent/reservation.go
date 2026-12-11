package rent

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const reservationShort = "View or manage GPU rental reservations"
const reservationLong = "View reserved terms, submit a large-instance request, or quote and explicitly accept a conversion or extension."

// NewReservationCmd creates the group for rental reservation operations.
func NewReservationCmd() *naja.Command {
	cmd := &naja.Command{Use: "reservation", Short: reservationShort, Long: reservationLong, Args: naja.NoArgs, RunE: showHelp}
	cmd.AddCommand(NewReservationOptionsCmd(), NewReservationRequestCmd(), NewReservationConvertCmd(), NewReservationExtendCmd())
	return cmd
}

func validateDays(days int) error {
	if days < 1 || days > 30 {
		return errors.New("--days must be between 1 and 30")
	}
	return nil
}

const maxExactCents = min(math.MaxInt, 1<<53-1)

type reservationPurchase struct {
	rentalTarget
	days, expectedCents int
	quote, yes          bool
}

func (p *reservationPurchase) addFlags(cmd *naja.Command) {
	p.AddFlags(cmd)
	command.AddYesFlag(cmd, &p.yes)
	f := cmd.Flags()
	f.NewVar(&p.days, "days", 0, "number of reserved days (required)")
	f.NewVar(&p.quote, "quote", false, "show a quote without placing a purchase")
	f.NewVar(&p.expectedCents, "expected-total-price-cents", 0, "exact quoted total in integer USD cents (required with --yes)")
}

func (p *reservationPurchase) prepare(cmd *naja.Command, id string) error {
	if err := validateDays(p.days); err != nil {
		return err
	}
	if p.quote && (cmd.Flags().Changed("yes") || cmd.Flags().Changed("expected-total-price-cents")) {
		return errors.New("--quote cannot be combined with purchase confirmation or expected price flags")
	}
	if (p.yes || cmd.Flags().Changed("expected-total-price-cents")) && (p.expectedCents < 1 || p.expectedCents > maxExactCents) {
		return fmt.Errorf("--expected-total-price-cents must be a positive integer no greater than %d", maxExactCents)
	}
	if err := p.rentalTarget.prepare(cmd, id); err != nil {
		return err
	}
	if p.quote {
		return nil
	}
	return command.CheckConfirmation(cmd, p.JSON(), p.yes)
}

func (p *reservationPurchase) checkPrice(cmd *naja.Command, price float64) (int, error) {
	// Quotes can contain fractional cents, but the mutation takes a positive integer.
	// The SDK contract does not specify any rounding rule; never guess.
	if !(price > 0 && price <= maxExactCents) || math.Trunc(price) != price {
		return 0, fmt.Errorf("quoted price %g USD cents cannot be submitted as an exact positive integer; no purchase was sent", price)
	}
	cents := int(price)
	if cmd.Flags().Changed("expected-total-price-cents") && cents != p.expectedCents {
		return 0, fmt.Errorf("quote changed: expected %d USD cents, now %d USD cents; no purchase was sent. Review a new --quote", p.expectedCents, cents)
	}
	return cents, nil
}

func (p *reservationPurchase) mutationError(action string, err error) error {
	return command.MutationError(action, err, showReconciliation(p.id)+" and verify the reservation term and billing")
}

func utcTimestamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

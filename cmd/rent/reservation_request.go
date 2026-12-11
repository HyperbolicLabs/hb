package rent

import (
	"errors"
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const reservationRequestShort = "Request a large GPU reservation without purchasing"
const reservationRequestLong = "Send Hyperbolic a request for a large GPU instance. This is not a purchase and does not create a rental."

type reservationRequestCommander struct {
	command.API
	count int
	yes   bool
}

// NewReservationRequestCmd creates the large-instance request command.
func NewReservationRequestCmd() *naja.Command {
	return newReservationRequestCmd(&reservationRequestCommander{})
}

func newReservationRequestCmd(c *reservationRequestCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "request", Short: reservationRequestShort, Long: reservationRequestLong, Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error { return c.prepare(cmd) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddFlags(cmd)
	command.AddYesFlag(cmd, &c.yes)
	cmd.Flags().NewVar(&c.count, "count", 0, "number of GPUs to request (required)")
	return cmd
}

func (c *reservationRequestCommander) prepare(cmd *naja.Command) error {
	if c.count < 1 {
		return errors.New("--count must be positive")
	}
	if err := c.Prepare(cmd); err != nil {
		return err
	}
	return command.CheckConfirmation(cmd, c.JSON(), c.yes)
}

func (c *reservationRequestCommander) run(cmd *naja.Command) error {
	detail := fmt.Sprintf("Request a large instance reservation for %d GPUs. No rental will be created or purchased.", c.count)
	if err := command.Confirm(cmd, c.JSON(), c.yes, detail); err != nil {
		return err
	}
	r, err := c.Client.Rentals.RequestReservation(cmd.Context(), hyperbolic.RequestReservationParams{GPUCount: c.count})
	if err != nil {
		return command.MutationError("request reservation", err, "contact Hyperbolic to verify the request was received")
	}
	if r.Message == "" {
		return errors.New("API returned no reservation request acknowledgment; contact Hyperbolic to verify receipt before resubmitting")
	}
	if c.JSON() {
		return command.WriteJSON(cmd, r)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Reservation request submitted: %s\n", terminalText(r.Message))
	return err
}

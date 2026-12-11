package rent

import (
	"context"
	"errors"
	"fmt"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const waitShort = "Wait for a GPU rental to be running"
const waitLong = "Poll a rental until it is running, has failed or ended, or the timeout expires. Waiting never changes the rental."

const waitInterval = 5 * time.Second

type waitCommander struct {
	rentalTarget
	timeout, interval time.Duration
}

// NewWaitCmd creates the rental readiness command.
func NewWaitCmd() *naja.Command { return newWaitCmd(&waitCommander{}) }

func newWaitCmd(c *waitCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "wait RENTAL_ID", Short: waitShort, Long: waitLong, Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error { return c.prepare(cmd, args[0]) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddFlags(cmd)
	cmd.Flags().NewVar(&c.timeout, "timeout", 15*time.Minute, "maximum time to wait for Running")
	return cmd
}

func (c *waitCommander) prepare(cmd *naja.Command, id string) error {
	if c.timeout <= 0 {
		return errors.New("--timeout must be positive")
	}
	if c.interval == 0 {
		c.interval = waitInterval
	}
	return c.rentalTarget.prepare(cmd, id)
}

func (c *waitCommander) run(cmd *naja.Command) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), c.timeout)
	defer cancel()
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	var last hyperbolic.RentalStatus
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("wait for rental %q: %w", c.id, err)
		}
		r, err := c.active(ctx)
		if err != nil {
			return err
		}
		switch r.Status {
		case hyperbolic.RentalStatusRunning:
			if c.JSON() {
				return command.WriteJSON(cmd, r)
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "Rental %s is running.\n", terminalText(c.id))
			return err
		case hyperbolic.RentalStatusFailed, hyperbolic.RentalStatusTerminating, hyperbolic.RentalStatusTerminated:
			return fmt.Errorf("rental %q is %s", c.id, r.Status)
		}
		if r.Status != last {
			if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "Rental %s: %s\n", terminalText(c.id), terminalText(string(r.Status))); err != nil {
				return err
			}
			last = r.Status
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for rental %q: %w", c.id, ctx.Err())
		case <-ticker.C:
		}
	}
}

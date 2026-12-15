package terminate

import (
	"context"
	"errors"
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/rentalcmd"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const terminateShortDesc = "End a rental and delete its local disk"

const terminateLongDesc = `Terminate a rental. Billing stops when it ends. Its local disk is deleted;
network volumes are separate. Pass --yes to confirm without a prompt.`

type terminateCommander struct {
	session    rentalcmd.Session
	output     command.Output
	yes        bool
	confirmYes bool
	confirm    func(string) error
}

// NewTerminateCmd requests termination of a single rental.
func NewTerminateCmd() *naja.Command { return newTerminateCmd(&terminateCommander{}) }

func newTerminateCmd(cmder *terminateCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "terminate ID",
		Short: terminateShortDesc,
		Long:  terminateLongDesc,
		Example: `  hb terminate ID
  hb terminate ID --yes --json`,
		ValidArgsFunction: rentalcmd.CompleteID,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args[0])
		},
	}
	cmder.session.AddFlags(cmd)
	command.AddYesFlag(cmd, &cmder.yes)
	cmder.output.AddFlags(cmd)
	return cmd
}

func (c *terminateCommander) prepare(cmd *naja.Command) error {
	c.confirmYes, c.yes = c.yes, false
	if err := naja.ExactArgs(1)(cmd, cmd.Flags().Args()); err != nil {
		return err
	}
	if err := rental.ValidateID(cmd.Flags().Args()[0]); err != nil {
		return err
	}
	if err := c.output.Prepare(cmd); err != nil {
		return err
	}
	if err := c.session.Prepare(cmd); err != nil {
		return err
	}
	c.session.Styled = !c.output.JSON() && ui.Styled(cmd.ErrOrStderr())
	if c.confirm == nil || c.output.JSON() {
		return command.CheckConfirmation(cmd, c.output.JSON(), c.confirmYes)
	}
	return nil
}

func (c *terminateCommander) run(cmd *naja.Command, id string) error {
	ctx := cmd.Context()
	r, err := c.session.Get(ctx, id)
	if errors.Is(err, rental.ErrEnded) {
		return fmt.Errorf("rental %s has already ended", id)
	}
	if err != nil {
		return err
	}
	if !c.confirmYes {
		detail := fmt.Sprintf("Terminate rental %s (%s) and delete its local disk?", id, describe(r))
		if c.confirm != nil {
			err = c.confirm(detail)
		} else {
			err = command.Confirm(cmd, c.output.JSON(), c.confirmYes, detail)
		}
		if err != nil {
			return fmt.Errorf("%w; nothing was terminated", err)
		}
	}

	var result *hyperbolic.RentalTermination
	err = c.session.Call(ctx, "Terminating "+id, func(ctx context.Context) (err error) {
		result, err = c.session.Client.Rentals.Terminate(ctx, hyperbolic.TerminateRentalParams{RentalID: id})
		return err
	})
	if err != nil {
		return fmt.Errorf("could not terminate rental %s: %w", id, err)
	}
	if c.output.JSON() {
		return command.WriteJSON(cmd, result)
	}
	return rentalcmd.PrintLine(cmd.OutOrStdout(), fmt.Sprintf("Termination requested for rental %s. Check with hb status %s.", id, id))
}

// describe names what a rental is, so the question says what will be lost.
func describe(r hyperbolic.RentalWithStatus) string {
	text := fmt.Sprintf("%dx %s in %s", r.GPUCount, r.GPUType, r.Region)
	if label := r.Label.GetOrEmpty(); label != "" {
		text += ", labelled " + label
	}
	if t, err := rental.CurrentTerm(r.CurrentTerm); err == nil && t.Type != "" && t.HasHourlyRate {
		text += fmt.Sprintf(", %s/hr %s", rentalcmd.Dollars(t.CostPerHourCents), t.Type)
	}
	return text
}

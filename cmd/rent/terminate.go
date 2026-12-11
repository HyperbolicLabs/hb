package rent

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const terminateShort = "Terminate a GPU rental"
const terminateLong = "Submit termination for the specified rental. This cannot be undone; the API acknowledges submission, not completed cleanup."

type terminateCommander struct {
	rentalTarget
	yes bool
}

// NewTerminateCmd creates the guarded rental termination command.
func NewTerminateCmd() *naja.Command { return newTerminateCmd(&terminateCommander{}) }

func newTerminateCmd(c *terminateCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "terminate RENTAL_ID", Short: terminateShort, Long: terminateLong, Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error { return c.prepare(cmd, args[0]) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddFlags(cmd)
	command.AddYesFlag(cmd, &c.yes)
	return cmd
}

func (c *terminateCommander) prepare(cmd *naja.Command, id string) error {
	if err := c.rentalTarget.prepare(cmd, id); err != nil {
		return err
	}
	return command.CheckConfirmation(cmd, c.JSON(), c.yes)
}

func (c *terminateCommander) run(cmd *naja.Command) error {
	ctx := cmd.Context()
	r, err := c.active(ctx)
	if err != nil {
		return err
	}
	if _, err := r.ManagedCluster.Get(); err == nil {
		return fmt.Errorf("rental %q is a managed cluster node pool; terminate it through the cluster", c.id)
	}
	if r.Status == hyperbolic.RentalStatusTerminating || r.Status == hyperbolic.RentalStatusTerminated {
		return fmt.Errorf("rental %q is already %s", c.id, r.Status)
	}
	detail := fmt.Sprintf("Permanently end rental %q (label %q). Work will be interrupted and instance-local data may be lost.", c.id, r.Label.GetOrEmpty())
	if term, err := r.CurrentTerm.Discriminator(); err == nil && term != "" {
		detail += fmt.Sprintf(" Term: %s.", terminalText(term))
	}
	if err := command.Confirm(cmd, c.JSON(), c.yes, detail); err != nil {
		return err
	}
	result, err := c.Client.Rentals.Terminate(ctx, hyperbolic.TerminateRentalParams{RentalID: c.id})
	if err != nil {
		return command.MutationError("terminate rental", err, showReconciliation(c.id))
	}
	if err := checkAcknowledgement(c.id, result.RentalID); err != nil {
		return command.MutationError("terminate rental", err, showReconciliation(c.id))
	}
	if c.JSON() {
		return command.WriteJSON(cmd, result)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Termination submitted for %s: %s\n", terminalText(result.RentalID), terminalText(result.Message))
	return err
}

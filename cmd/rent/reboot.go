package rent

import (
	"errors"
	"fmt"
	"slices"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const rebootShort = "Reboot a specific rental instance"
const rebootLong = "Reboot one running instance that supports reboot. Use the exact instance reference from rent show."

type rebootCommander struct {
	rentalTarget
	instance string
	yes      bool
}

// NewRebootCmd creates the guarded rental instance reboot command.
func NewRebootCmd() *naja.Command { return newRebootCmd(&rebootCommander{}) }

func newRebootCmd(c *rebootCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "reboot RENTAL_ID", Short: rebootShort, Long: rebootLong, Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error { return c.prepare(cmd, args[0]) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddFlags(cmd)
	command.AddYesFlag(cmd, &c.yes)
	cmd.Flags().NewVar(&c.instance, "instance", "", "exact instance reference from rent show (required)")
	return cmd
}

func (c *rebootCommander) prepare(cmd *naja.Command, id string) error {
	if err := validateTarget(c.instance, "--instance"); err != nil {
		return err
	}
	if err := c.rentalTarget.prepare(cmd, id); err != nil {
		return err
	}
	return command.CheckConfirmation(cmd, c.JSON(), c.yes)
}

func (c *rebootCommander) run(cmd *naja.Command) error {
	ctx := cmd.Context()
	r, err := c.active(ctx)
	if err != nil {
		return err
	}
	if _, err := r.ManagedCluster.Get(); err == nil {
		return fmt.Errorf("rental %q is a managed cluster node pool and cannot be rebooted individually", c.id)
	}
	if r.Status != hyperbolic.RentalStatusRunning {
		return fmt.Errorf("rental %q is not running", c.id)
	}
	if r.Instances == nil {
		return errors.New("API did not report rental instances; cannot check reboot support")
	}
	idx := slices.IndexFunc(*r.Instances, func(i hyperbolic.RentalInstance) bool { return i.InstanceRef == c.instance })
	if idx < 0 {
		return fmt.Errorf("instance %q does not belong to rental %q", c.instance, c.id)
	}
	if !(*r.Instances)[idx].SupportsReboot {
		return fmt.Errorf("instance %q does not support reboot", c.instance)
	}
	detail := fmt.Sprintf("Reboot instance %q of rental %q. Running work will be interrupted and unsaved memory contents lost.", c.instance, c.id)
	if err := command.Confirm(cmd, c.JSON(), c.yes, detail); err != nil {
		return err
	}
	result, err := c.Client.Rentals.RebootInstance(ctx, hyperbolic.RebootRentalInstanceParams{RentalID: c.id, InstanceRef: c.instance})
	if err == nil {
		err = checkAcknowledgement(c.id, result.RentalID)
		if err == nil && result.InstanceRef != c.instance {
			err = fmt.Errorf("API did not acknowledge instance %q: %w", c.instance, hyperbolic.ErrOutcomeUnknown)
		}
	}
	if err != nil {
		return command.MutationError("reboot instance", err, showReconciliation(c.id)+" and verify the instance state")
	}
	if c.JSON() {
		return command.WriteJSON(cmd, result)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Reboot submitted for %s: %s\n", terminalText(result.InstanceRef), terminalText(result.Message))
	return err
}

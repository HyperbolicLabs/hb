package sshkey

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const detachShortDesc = "Deauthorize a saved SSH public key on a rental"
const detachLongDesc = `Detach a saved SSH public key from a running or pending virtual machine rental that supports SSH key updates. This does not delete the account key.`

type detachCommander struct {
	rentalKeyTarget
	yes bool
}

func newDetachCmd(c *detachCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "detach KEY_ID",
		Short: detachShortDesc,
		Long:  detachLongDesc,
		Args:  naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error {
			return c.prepare(cmd, args[0])
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return c.run(cmd)
		},
	}
	c.addFlags(cmd)
	command.AddYesFlag(cmd, &c.yes)
	return cmd
}

func (c *detachCommander) prepare(cmd *naja.Command, rawID string) error {
	if err := c.rentalKeyTarget.prepare(cmd, rawID); err != nil {
		return err
	}
	return command.CheckConfirmation(cmd, c.api.JSON(), c.yes)
}

func (c *detachCommander) run(cmd *naja.Command) error {
	detail := fmt.Sprintf("Detach SSH key %d from rental %q? It will no longer authorize new SSH connections to that rental.", c.id, c.rentalID)
	if err := command.Confirm(cmd, c.api.JSON(), c.yes, detail); err != nil {
		return err
	}
	if err := c.checkEligibility(cmd); err != nil {
		return err
	}
	result, err := c.api.Client.Rentals.DetachSSHKey(cmd.Context(), hyperbolic.DetachSSHKeyParams{
		RentalID: c.rentalID, SSHPublicKeyID: c.id,
	})
	if err != nil {
		return command.APIError("detach SSH key", err)
	}
	return c.writeResult(cmd, result, "detachment", fmt.Sprintf("Detached SSH key %d from rental %q.", c.id, c.rentalID))
}

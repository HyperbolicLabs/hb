package sshkey

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const detachShortDesc = "Deauthorize a saved SSH public key on a rental"
const detachLongDesc = `Detach a saved SSH public key from a running or pending virtual machine rental
that supports SSH key updates. This does not remove the key from your account.
Pass --yes with --json or without a terminal.`

type detachCommander struct {
	rentalKeyTarget
	yes bool
}

func newDetachCmd(c *detachCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "detach KEY_ID --rental RENTAL_ID",
		Short:   detachShortDesc,
		Long:    detachLongDesc,
		Example: "  hb ssh-key detach 42 --rental rnt_123 --yes --json",
		Args:    naja.ExactArgs(1),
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
	yes := c.yes
	c.yes = false
	if err := c.rentalKeyTarget.prepare(cmd, rawID); err != nil {
		return err
	}
	detail := fmt.Sprintf("Detach SSH key %d from rental %q? It will no longer authorize new SSH connections to that rental.", c.id, c.rentalID)
	return command.Confirm(cmd, c.api.JSON(), yes, detail)
}

func (c *detachCommander) run(cmd *naja.Command) error {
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

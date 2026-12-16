package sshkey

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const attachShortDesc = "Authorize a saved SSH public key on a machine"
const attachLongDesc = `Attach a saved SSH public key to a running or pending virtual machine that supports SSH key updates.`

type attachCommander struct {
	machineKeyTarget
}

func newAttachCmd(c *attachCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "attach KEY_ID --machine MACHINE_ID",
		Short:   attachShortDesc,
		Long:    attachLongDesc,
		Example: "  hb ssh-key attach 42 --machine rnt_123",
		Args:    naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error {
			return c.prepare(cmd, args[0])
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return c.run(cmd)
		},
	}
	c.addFlags(cmd)
	return cmd
}

func (c *attachCommander) run(cmd *naja.Command) error {
	if err := c.checkEligibility(cmd); err != nil {
		return err
	}
	result, err := c.api.Client.Rentals.AttachSSHKey(cmd.Context(), hyperbolic.AttachSSHKeyParams{
		RentalID: c.machineID, SSHPublicKeyID: c.id,
	})
	if err != nil {
		return command.APIError("attach SSH key", err)
	}
	return c.writeResult(cmd, result, "attachment", fmt.Sprintf("Attached SSH key %d to machine %q.", c.id, c.machineID))
}

package sshkey

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const detachShortDesc = "Deauthorize a saved SSH public key on a machine"
const detachLongDesc = `Detach a saved SSH public key from a running or pending virtual machine
that supports SSH key updates. This does not remove the key from your account.
Pass --yes with --json or without a terminal.`

type detachCommander struct {
	machineKeyTarget
	yes bool
}

func newDetachCmd(c *detachCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "detach KEY_ID --machine MACHINE_ID",
		Short:   detachShortDesc,
		Long:    detachLongDesc,
		Example: "  hb ssh-key detach 42 --machine rnt_123 --yes --json",
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return c.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return c.run(cmd)
		},
	}
	c.addFlags(cmd)
	command.AddYesFlag(cmd, &c.yes)
	return cmd
}

func (c *detachCommander) prepare(cmd *naja.Command) error {
	yes := c.yes
	c.yes = false
	args := cmd.Flags().Args()
	if err := naja.ExactArgs(1)(cmd, args); err != nil {
		return err
	}
	if err := c.validate(args[0]); err != nil {
		return err
	}
	if err := c.api.PrepareGuarded(cmd, yes); err != nil {
		return err
	}
	detail := fmt.Sprintf("Detach SSH key %d from machine %q? It will no longer authorize new SSH connections to that machine.", c.id, c.machineID)
	return command.Confirm(cmd, c.api.JSON(), yes, detail)
}

func (c *detachCommander) run(cmd *naja.Command) error {
	if err := c.checkEligibility(cmd); err != nil {
		return err
	}
	result, err := c.api.Client.Rentals.DetachSSHKey(cmd.Context(), hyperbolic.DetachSSHKeyParams{
		RentalID: c.machineID, SSHPublicKeyID: c.id,
	})
	if err != nil {
		return command.APIError("detach SSH key", err)
	}
	return c.writeResult(cmd, result, "detachment", fmt.Sprintf("Detached SSH key %d from machine %q.", c.id, c.machineID))
}

package sshkey

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const removeShortDesc = "Remove a saved SSH public key from your account"
const removeLongDesc = `Remove an SSH public key from your account. Keys attached to live rentals cannot
be removed. Pass --yes with --json or without a terminal.`

type removeCommander struct {
	api command.API
	id  int
	yes bool
}

func newRemoveCmd(c *removeCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "remove KEY_ID",
		Short:   removeShortDesc,
		Long:    removeLongDesc,
		Example: "  hb ssh-key remove 42 --yes --json",
		Args:    naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error {
			return c.prepare(cmd, args[0])
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return c.run(cmd)
		},
	}
	c.api.AddFlags(cmd)
	command.AddYesFlag(cmd, &c.yes)
	return cmd
}

func (c *removeCommander) prepare(cmd *naja.Command, rawID string) error {
	yes := c.yes
	c.yes = false
	id, err := parseKeyID(rawID)
	if err != nil {
		return err
	}
	c.id = id
	if err := c.api.Prepare(cmd); err != nil {
		return err
	}
	detail := fmt.Sprintf("Remove SSH key %d from your account? It will no longer be available for new rentals.", c.id)
	return command.Confirm(cmd, c.api.JSON(), yes, detail)
}

func (c *removeCommander) run(cmd *naja.Command) error {
	key, err := c.api.Client.SSHKeys.Delete(cmd.Context(), hyperbolic.DeleteSSHKeyParams{ID: c.id})
	if err != nil {
		if hyperbolic.HasCode(err, hyperbolic.CodeSSHPublicKeyInUse) || hyperbolic.StatusCode(err) == 409 {
			return fmt.Errorf("remove SSH key: check whether key %d is attached to a live rental and detach it before removing it: %w", c.id, err)
		}
		return command.APIError("remove SSH key", err)
	}
	if c.api.JSON() {
		return command.WriteJSON(cmd, key)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Removed SSH key %d.\n", key.ID)
	return err
}

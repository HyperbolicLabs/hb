package sshkey

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const renameShortDesc = "Rename a saved SSH public key"
const renameLongDesc = `Change the name of a saved SSH public key without changing the key or its machine attachments.`

type renameCommander struct {
	api  command.API
	id   int
	name string
}

func newRenameCmd(c *renameCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "rename KEY_ID",
		Short: renameShortDesc,
		Long:  renameLongDesc,
		Args:  naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error {
			return c.prepare(cmd, args[0])
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return c.run(cmd)
		},
	}
	c.api.AddFlags(cmd)
	cmd.Flags().NewVar(&c.name, "name", "", "new name for the key (required)")
	return cmd
}

func (c *renameCommander) prepare(cmd *naja.Command, rawID string) error {
	id, err := parseKeyID(rawID)
	if err != nil {
		return err
	}
	c.id = id
	if err := validateName(c.name); err != nil {
		return err
	}
	return c.api.Prepare(cmd)
}

func (c *renameCommander) run(cmd *naja.Command) error {
	key, err := c.api.Client.SSHKeys.Update(cmd.Context(), hyperbolic.UpdateSSHKeyParams{ID: c.id, Name: c.name})
	if err != nil {
		return command.APIError("rename SSH key", err)
	}
	if c.api.JSON() {
		return command.WriteJSON(cmd, key)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Renamed SSH key %d to %q.\n", key.ID, key.Name.GetOrEmpty())
	return err
}

package sshkey

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/sshkey"
)

const addShortDesc = "Save an SSH public key from a file"
const addLongDesc = `Save one OpenSSH public key (usually a .pub file) to your account. Private keys are not accepted.`

type addCommander struct {
	api  command.API
	path string
	name string
}

func newAddCmd(c *addCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "add PUBLIC_KEY_FILE",
		Short: addShortDesc,
		Long:  addLongDesc,
		Args:  naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error {
			return c.prepare(cmd, args[0])
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return c.run(cmd)
		},
	}
	c.api.AddFlags(cmd)
	cmd.Flags().NewVar(&c.name, "name", "", "name to save with the key")
	return cmd
}

func (c *addCommander) prepare(cmd *naja.Command, path string) error {
	c.path = path
	if cmd.Flags().Changed("name") {
		if err := validateName(c.name); err != nil {
			return err
		}
	}
	return c.api.Prepare(cmd)
}

func (c *addCommander) run(cmd *naja.Command) error {
	public, err := sshkey.Read(c.path)
	if err != nil {
		return err
	}
	params := hyperbolic.CreateSSHKeyParams{PublicKey: public.Line}
	if cmd.Flags().Changed("name") {
		params.Name = &c.name
	}
	key, err := c.api.Client.SSHKeys.Create(cmd.Context(), params)
	if err != nil {
		reconcile := fmt.Sprintf("run `hb ssh-key list` with the same API settings and look for fingerprint %s", public.Fingerprint)
		return command.MutationError("add SSH key", sshkey.CreateError(err), reconcile)
	}
	if c.api.JSON() {
		return command.WriteJSON(cmd, key)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Added SSH key %d (%s).\n", key.ID, public.Fingerprint)
	return err
}

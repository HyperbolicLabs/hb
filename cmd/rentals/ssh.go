package rentals

import (
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/sshcmd"
)

const sshShortDesc = "Open a shell on a rental"

const sshLongDesc = `Open a shell on a rental over SSH. The rental must be Running.

To run one command instead, use hb rentals exec.`

type sshCommander struct {
	conn conn
}

func newSSHCmd(cmder *sshCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "ssh <rental-id>",
		Short: sshShortDesc,
		Long:  sshLongDesc,
		Example: `  hb rentals ssh <rental-id>
  hb rentals ssh <rental-id> --node 1 -i ~/.ssh/id_ed25519`,
		Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args[0])
		},
	}
	cmder.conn.addFlags(cmd)
	return cmd
}

func (c *sshCommander) prepare(cmd *naja.Command) error {
	return c.conn.prepare(cmd, "ssh")
}

func (c *sshCommander) run(cmd *naja.Command, id string) error {
	ep, err := c.conn.endpoint(cmd.Context(), id)
	if err != nil {
		return err
	}
	opts, err := c.conn.options(false)
	if err != nil {
		return err
	}
	return c.conn.run(cmd, sshcmd.SSH(ep, opts, nil, nil))
}

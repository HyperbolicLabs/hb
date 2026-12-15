package ssh

import (
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/rentalcmd"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
)

const sshShortDesc = "Open a shell on a rental"

const sshLongDesc = `Open a shell on a running rental over SSH.`

type sshCommander struct {
	conn rentalcmd.Conn
}

// NewSSHCmd opens a shell on a running rental.
func NewSSHCmd() *naja.Command { return newSSHCmd(&sshCommander{}) }

func newSSHCmd(cmder *sshCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "ssh ID",
		Short: sshShortDesc,
		Long:  sshLongDesc,
		Example: `  hb ssh ID
  hb ssh --node 1 -i ~/.ssh/id_ed25519 ID`,
		Args:              naja.ExactArgs(1),
		ValidArgsFunction: rentalcmd.CompleteID,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args[0])
		},
	}
	cmder.conn.AddFlags(cmd)
	return cmd
}

func (c *sshCommander) prepare(cmd *naja.Command) error {
	return c.conn.Prepare(cmd, "ssh")
}

func (c *sshCommander) run(cmd *naja.Command, id string) error {
	ep, err := c.conn.Endpoint(cmd.Context(), id)
	if err != nil {
		return err
	}
	opts, err := c.conn.Options(false)
	if err != nil {
		return err
	}
	return c.conn.Run(cmd, sshcmd.SSH(ep, opts, nil, nil))
}

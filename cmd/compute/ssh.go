package compute

import (
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/sshcmd"
)

const sshShortDesc = "Open a shell on a machine"

const sshLongDesc = `Open a shell on a running machine over SSH.`

type sshCommander struct {
	conn sshConnection
}

// NewSSHCmd opens a shell on a running machine.
func NewSSHCmd() *naja.Command { return newSSHCmd(&sshCommander{}) }

func newSSHCmd(cmder *sshCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "ssh ID",
		Short: sshShortDesc,
		Long:  sshLongDesc,
		Example: `  hb compute ssh ID
  hb compute ssh --node 1 -i ~/.ssh/id_ed25519 ID`,
		Args:              naja.ExactArgs(1),
		ValidArgsFunction: completeMachineID,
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

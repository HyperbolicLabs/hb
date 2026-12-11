package rentals

import (
	"errors"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/sshcmd"
)

const execShortDesc = "Run a command on a rental and exit with its status"

const execLongDesc = `Run a command on a rental over SSH and exit with its status.

Everything after the rental id is the command, so hb's own flags go before
the id. The command's arguments are quoted for the remote shell, so they
arrive as you typed them. ssh runs in batch mode: it fails instead of
asking for a password or passphrase.`

type execCommander struct {
	conn conn
}

func newExecCmd(cmder *execCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "exec <rental-id> [--] <command> [args...]",
		Short: execShortDesc,
		Long:  execLongDesc,
		Example: `  hb rentals exec <rental-id> nvidia-smi
  hb rentals exec --node 1 <rental-id> -- python train.py --epochs 3`,
		Args: naja.MinimumNArgs(2),
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args[0], args[1:])
		},
	}
	cmder.conn.addFlags(cmd)
	// Stop parsing hb's flags at the rental id, so the command keeps its own.
	cmd.Flags().SetInterspersed(false)
	return cmd
}

func (c *execCommander) prepare(cmd *naja.Command) error {
	return c.conn.prepare(cmd, "ssh")
}

func (c *execCommander) run(cmd *naja.Command, id string, command []string) error {
	if len(command) > 0 && command[0] == "--" {
		command = command[1:]
	}
	if len(command) == 0 {
		return errors.New("no command to run after the rental id")
	}
	ep, err := c.conn.endpoint(cmd.Context(), id)
	if err != nil {
		return err
	}
	opts, err := c.conn.options(true)
	if err != nil {
		return err
	}
	return c.conn.run(cmd, sshcmd.SSH(ep, opts, nil, command))
}

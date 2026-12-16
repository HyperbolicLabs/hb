package compute

import (
	"errors"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/sshcmd"
)

const execShortDesc = "Run a command and return its exit status"

const execLongDesc = `Run a command on a machine over SSH and exit with its status. Everything
after the machine ID is the command, so hb's flags go before the ID.`

type execCommander struct {
	conn sshConnection
}

// NewExecCmd runs a remote command and returns its exit status.
func NewExecCmd() *naja.Command { return newExecCmd(&execCommander{}) }

func newExecCmd(cmder *execCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "exec ID [--] COMMAND...",
		Short: execShortDesc,
		Long:  execLongDesc,
		Example: `  hb compute exec ID -- nvidia-smi
  hb compute exec --node 1 ID -- python train.py --epochs 3`,
		Args:              naja.MinimumNArgs(2),
		ValidArgsFunction: completeMachineID,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args[0], args[1:])
		},
	}
	cmder.conn.addFlags(cmd)
	// Stop parsing hb's flags at the machine ID, so the command keeps its own.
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
		return errors.New("no command to run after the machine ID")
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

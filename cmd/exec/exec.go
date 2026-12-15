package exec

import (
	"errors"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/rentalcmd"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
)

const execShortDesc = "Run a command and return its exit status"

const execLongDesc = `Run a command on a rental over SSH and exit with its status. Everything
after the rental id is the command, so hb's flags go before the id.`

type execCommander struct {
	conn rentalcmd.Conn
}

// NewExecCmd runs a remote command and returns its exit status.
func NewExecCmd() *naja.Command { return newExecCmd(&execCommander{}) }

func newExecCmd(cmder *execCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "exec ID [--] COMMAND...",
		Short: execShortDesc,
		Long:  execLongDesc,
		Example: `  hb exec ID -- nvidia-smi
  hb exec --node 1 ID -- python train.py --epochs 3`,
		Args:              naja.MinimumNArgs(2),
		ValidArgsFunction: rentalcmd.CompleteID,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args[0], args[1:])
		},
	}
	cmder.conn.AddFlags(cmd)
	// Stop parsing hb's flags at the rental id, so the command keeps its own.
	cmd.Flags().SetInterspersed(false)
	return cmd
}

func (c *execCommander) prepare(cmd *naja.Command) error {
	return c.conn.Prepare(cmd, "ssh")
}

func (c *execCommander) run(cmd *naja.Command, id string, command []string) error {
	if len(command) > 0 && command[0] == "--" {
		command = command[1:]
	}
	if len(command) == 0 {
		return errors.New("no command to run after the rental id")
	}
	ep, err := c.conn.Endpoint(cmd.Context(), id)
	if err != nil {
		return err
	}
	opts, err := c.conn.Options(true)
	if err != nil {
		return err
	}
	return c.conn.Run(cmd, sshcmd.SSH(ep, opts, nil, command))
}

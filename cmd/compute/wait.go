package compute

import (
	"errors"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const waitShortDesc = "Wait for SSH on an existing machine"

const waitLongDesc = `Wait until all nodes of an existing machine answer with an SSH banner.
This does not rent a machine. Stopping the wait does not end billing.`

type waitCommander struct {
	session session
	output  command.Output
	probe   sshWait
}

// NewWaitCmd creates the wait command.
func NewWaitCmd() *naja.Command { return newWaitCmd(&waitCommander{}) }

func newWaitCmd(cmder *waitCommander) *naja.Command {
	cmder.probe.setDefaults()
	cmd := &naja.Command{
		Use:   "wait ID",
		Short: waitShortDesc,
		Long:  waitLongDesc,
		Example: `  hb compute wait r_7kd2
  hb compute wait r_7kd2 --timeout 5m`,
		Args:              naja.ExactArgs(1),
		ValidArgsFunction: completeMachineID,
		PreRunE: func(cmd *naja.Command, args []string) error {
			return cmder.prepare(cmd, args[0])
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args[0])
		},
	}
	cmder.session.addFlags(cmd)
	cmder.output.AddFlags(cmd)
	cmd.Flags().NewVar(&cmder.probe.timeout, "timeout", defaultWaitTimeout, "how long to wait for SSH")
	return cmd
}

func (c *waitCommander) prepare(cmd *naja.Command, id string) error {
	if err := rental.ValidateID(id); err != nil {
		return err
	}
	if c.probe.timeout <= 0 {
		return errors.New("--timeout must be more than 0")
	}
	if err := c.output.Prepare(cmd); err != nil {
		return err
	}
	if err := c.session.prepare(cmd); err != nil {
		return err
	}
	c.session.styled = !c.output.JSON() && ui.Styled(cmd.ErrOrStderr())
	return nil
}

func (c *waitCommander) run(cmd *naja.Command, id string) error {
	errw := cmd.ErrOrStderr()
	r, err := c.probe.wait(cmd.Context(), &c.session, errw, id)
	if err != nil {
		return err
	}
	quotedID := sshcmd.Quote([]string{id})
	c.session.say(errw, ui.Good, "Ready. Connect: "+emphasize("hb compute ssh "+quotedID)+"    End machine: "+emphasize("hb compute terminate "+quotedID))
	if c.output.JSON() {
		return command.WriteJSON(cmd, r)
	}
	return printLine(cmd.OutOrStdout(), id)
}

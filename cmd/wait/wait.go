package wait

import (
	"errors"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/rentalcmd"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const waitShortDesc = "Wait for SSH on an existing rental"

const waitLongDesc = `Wait until all nodes of an existing rental answer with an SSH banner.
This does not create a rental. Stopping the wait does not end billing.`

type waitCommander struct {
	session rentalcmd.Session
	output  command.Output
	probe   rentalcmd.SSHWait
}

// NewWaitCmd creates the wait command.
func NewWaitCmd() *naja.Command { return newWaitCmd(&waitCommander{}) }

func newWaitCmd(cmder *waitCommander) *naja.Command {
	cmder.probe.SetDefaults()
	cmd := &naja.Command{
		Use:   "wait ID",
		Short: waitShortDesc,
		Long:  waitLongDesc,
		Example: `  hb wait r_7kd2
  hb wait r_7kd2 --timeout 5m`,
		Args:              naja.ExactArgs(1),
		ValidArgsFunction: rentalcmd.CompleteID,
		PreRunE: func(cmd *naja.Command, args []string) error {
			return cmder.prepare(cmd, args[0])
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args[0])
		},
	}
	cmder.session.AddFlags(cmd)
	cmder.output.AddFlags(cmd)
	cmd.Flags().NewVar(&cmder.probe.Timeout, "timeout", rentalcmd.DefaultWaitTimeout, "how long to wait for SSH")
	return cmd
}

func (c *waitCommander) prepare(cmd *naja.Command, id string) error {
	if err := rental.ValidateID(id); err != nil {
		return err
	}
	if c.probe.Timeout <= 0 {
		return errors.New("--timeout must be more than 0")
	}
	if err := c.output.Prepare(cmd); err != nil {
		return err
	}
	if err := c.session.Prepare(cmd); err != nil {
		return err
	}
	c.session.Styled = !c.output.JSON() && ui.Styled(cmd.ErrOrStderr())
	return nil
}

func (c *waitCommander) run(cmd *naja.Command, id string) error {
	errw := cmd.ErrOrStderr()
	r, err := c.probe.Wait(cmd.Context(), &c.session, errw, id)
	if err != nil {
		return err
	}
	quotedID := sshcmd.Quote([]string{id})
	c.session.Say(errw, ui.Good, "Ready. Connect: "+rentalcmd.Emphasize("hb ssh "+quotedID)+"    End rental: "+rentalcmd.Emphasize("hb terminate "+quotedID))
	if c.output.JSON() {
		return command.WriteJSON(cmd, r)
	}
	return rentalcmd.PrintLine(cmd.OutOrStdout(), id)
}

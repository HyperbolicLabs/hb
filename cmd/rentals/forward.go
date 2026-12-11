package rentals

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/sshcmd"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const forwardShortDesc = "Reach a port on a rental from localhost"

const forwardLongDesc = `Reach a port on a rental from localhost, through an SSH tunnel, until you
press Ctrl+C.

<port> forwards the same port number. <local>:<remote> listens on <local>
here and reaches <remote> on the rental. The tunnel listens on 127.0.0.1
only. The local URL is printed on stdout once ssh is starting.`

type forwardCommander struct {
	conn   conn
	local  int
	remote int
}

func newForwardCmd(cmder *forwardCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "forward <rental-id> <port>|<local>:<remote>",
		Short: forwardShortDesc,
		Long:  forwardLongDesc,
		Example: `  hb rentals forward <rental-id> 8000
  hb rentals forward <rental-id> 9000:8888`,
		Args: naja.ExactArgs(2),
		PreRunE: func(cmd *naja.Command, args []string) error {
			return cmder.prepare(cmd, args[1])
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args[0])
		},
	}
	cmder.conn.addFlags(cmd)
	return cmd
}

func (c *forwardCommander) prepare(cmd *naja.Command, ports string) error {
	local, remote, found := strings.Cut(ports, ":")
	if !found {
		remote = local
	}
	var err error
	if c.local, err = parsePort(local); err != nil {
		return err
	}
	if c.remote, err = parsePort(remote); err != nil {
		return err
	}
	return c.conn.prepare(cmd, "ssh")
}

func (c *forwardCommander) run(cmd *naja.Command, id string) error {
	ep, err := c.conn.endpoint(cmd.Context(), id)
	if err != nil {
		return err
	}
	opts, err := c.conn.options(true)
	if err != nil {
		return err
	}
	tunnel := []string{"-N", "-o", "ExitOnForwardFailure=yes", "-L", fmt.Sprintf("127.0.0.1:%d:localhost:%d", c.local, c.remote)}
	if err := println(cmd.OutOrStdout(), fmt.Sprintf("http://localhost:%d", c.local)); err != nil {
		return err
	}
	c.conn.session.say(cmd.ErrOrStderr(), ui.Muted, fmt.Sprintf("Forwarding localhost:%d to port %d on rental %s. Press Ctrl+C to stop.", c.local, c.remote, id))
	err = c.conn.run(cmd, sshcmd.SSH(ep, opts, tunnel, nil))
	if errors.Is(err, context.Canceled) {
		return nil // Ctrl+C is how a tunnel ends
	}
	return err
}

func parsePort(s string) (int, error) {
	port, err := strconv.Atoi(s)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("%q is not a port number from 1 to 65535", s)
	}
	return port, nil
}

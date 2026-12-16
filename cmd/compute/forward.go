package compute

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/sshcmd"
)

const forwardShortDesc = "Reach a port on a machine from localhost"

const forwardLongDesc = `Reach a port on a machine at localhost through an SSH tunnel, until Ctrl+C.
Use <local>:<remote> when the local port should differ.`

type forwardCommander struct {
	conn   sshConnection
	local  int
	remote int
}

// NewForwardCmd forwards a local port to a machine.
func NewForwardCmd() *naja.Command { return newForwardCmd(&forwardCommander{}) }

func newForwardCmd(cmder *forwardCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "forward ID [LOCAL:]REMOTE",
		Short: forwardShortDesc,
		Long:  forwardLongDesc,
		Example: `  hb compute forward ID 8000
  hb compute forward ID 9000:8888`,
		Args:              naja.ExactArgs(2),
		ValidArgsFunction: completeMachineID,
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
	if _, err := lipgloss.Fprintln(cmd.OutOrStdout(), fmt.Sprintf("http://localhost:%d", c.local)); err != nil {
		return err
	}
	c.conn.status(cmd, fmt.Sprintf("Forwarding localhost:%d to port %d on machine %s. Press Ctrl+C to stop.", c.local, c.remote, id))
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

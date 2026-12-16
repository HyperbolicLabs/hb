package compute

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

// sshConnection holds shared flags and connection setup for commands that reach a machine over SSH.
type sshConnection struct {
	session  session
	node     int
	identity string
	program  string // the resolved path of ssh or scp
}

// addFlags registers the API URL and SSH connection flags.
func (c *sshConnection) addFlags(cmd *naja.Command) {
	c.session.addFlags(cmd)
	flags := cmd.Flags()
	flags.NewVar(&c.node, "node", 0, "which node of a multi-node machine, counting from 0")
	flags.NewVarP(&c.identity, "identity", "i", "", "private key file to connect with, passed to ssh -i")
}

// prepare validates the flags, locates the SSH program, and prepares the API client.
func (c *sshConnection) prepare(cmd *naja.Command, program string) error {
	if c.node < 0 {
		return errors.New("--node must be 0 or more")
	}
	if c.identity != "" {
		if _, err := os.Stat(c.identity); err != nil {
			return fmt.Errorf("--identity: %w", err)
		}
	}
	path, err := exec.LookPath(program)
	if err != nil {
		return fmt.Errorf("hb needs %s on your PATH: %w", program, err)
	}
	c.program = path
	c.session.styled = ui.Styled(cmd.ErrOrStderr())
	return c.session.prepare(cmd)
}

// endpoint finds and validates the SSH endpoint for the selected machine node.
func (c *sshConnection) endpoint(ctx context.Context, id string) (hyperbolic.SSHEndpoint, error) {
	r, err := c.session.get(ctx, id)
	if err != nil {
		return hyperbolic.SSHEndpoint{}, err
	}
	ep, err := rental.Endpoint(r, c.node)
	if err != nil {
		return ep, err
	}
	if err := sshcmd.ValidateEndpoint(ep); err != nil {
		return hyperbolic.SSHEndpoint{}, fmt.Errorf("machine %q node %d: %w", id, c.node, err)
	}
	return ep, nil
}

// options returns the SSH settings, creating the known_hosts directory if needed.
func (c *sshConnection) options(batch bool) (sshcmd.Options, error) {
	path, err := config.Path()
	if err != nil {
		return sshcmd.Options{}, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return sshcmd.Options{}, err
	}
	return sshcmd.Options{Identity: c.identity, KnownHosts: filepath.Join(dir, "known_hosts"), Batch: batch}, nil
}

// run runs the SSH program with the command's input and output streams.
func (c *sshConnection) run(cmd *naja.Command, args []string) error {
	return sshcmd.Run(cmd.Context(), c.program, args, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
}

// status writes a muted SSH status line to stderr.
func (c *sshConnection) status(cmd *naja.Command, text string) {
	c.session.say(cmd.ErrOrStderr(), ui.Muted, text)
}

package rentalcmd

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

// Conn holds shared flags and connection setup for commands that reach a rental over SSH.
type Conn struct {
	session  Session
	node     int
	identity string
	program  string // the resolved path of ssh or scp
}

// AddFlags registers the API URL and SSH connection flags.
func (c *Conn) AddFlags(cmd *naja.Command) {
	c.session.AddFlags(cmd)
	flags := cmd.Flags()
	flags.NewVar(&c.node, "node", 0, "which node of a multi-node rental, counting from 0")
	flags.NewVarP(&c.identity, "identity", "i", "", "private key file to connect with, passed to ssh -i")
}

// Prepare validates the flags, locates the SSH program, and prepares the API client.
func (c *Conn) Prepare(cmd *naja.Command, program string) error {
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
	c.session.Styled = ui.Styled(cmd.ErrOrStderr())
	return c.session.Prepare(cmd)
}

// Endpoint finds and validates the SSH endpoint for the selected rental node.
func (c *Conn) Endpoint(ctx context.Context, id string) (hyperbolic.SSHEndpoint, error) {
	r, err := c.session.Get(ctx, id)
	if err != nil {
		return hyperbolic.SSHEndpoint{}, err
	}
	ep, err := rental.Endpoint(r, c.node)
	if err != nil {
		return ep, err
	}
	if err := sshcmd.ValidateEndpoint(ep); err != nil {
		return hyperbolic.SSHEndpoint{}, fmt.Errorf("rental %q node %d: %w", id, c.node, err)
	}
	return ep, nil
}

// Options returns the SSH settings, creating the known_hosts directory if needed.
func (c *Conn) Options(batch bool) (sshcmd.Options, error) {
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

// Run runs the SSH program with the command's input and output streams.
func (c *Conn) Run(cmd *naja.Command, args []string) error {
	return sshcmd.Run(cmd.Context(), c.program, args, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
}

// Status writes a muted SSH status line to stderr.
func (c *Conn) Status(cmd *naja.Command, text string) {
	c.session.Say(cmd.ErrOrStderr(), ui.Muted, text)
}

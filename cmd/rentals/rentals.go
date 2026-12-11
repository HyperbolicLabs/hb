// Package rentals holds hb rentals, also typed hb rent: the commands that rent
// a GPU machine, reach it over SSH, and terminate it. Each maps to the SDK's
// Rentals service.
package rentals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"charm.land/lipgloss/v2"
	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const rentalsShortDesc = "Rent GPU machines, reach them over SSH, and terminate them"

const rentalsLongDesc = `Rent GPU machines, reach them over SSH, and terminate them.

These commands need an API key: run hb key set, or set HYPERBOLIC_API_KEY.
Run hb gpus to see what you can rent.

SSH commands use the ssh and scp already on your PATH, with your own keys
and agent. Host keys of rented machines are kept in known_hosts next to
hb's config file, not in ~/.ssh/known_hosts, because addresses are reused.`

// NewRentalsCmd creates the rentals command group.
func NewRentalsCmd() *naja.Command {
	cmd := &naja.Command{
		Use:     "rentals",
		Aliases: []string{"rent"},
		Short:   rentalsShortDesc,
		Long:    rentalsLongDesc,
		Example: `  hb rentals up --gpu h100 --wait
  hb rentals ls
  hb rentals exec <rental-id> -- nvidia-smi
  hb rentals down <rental-id>`,
		Args: naja.NoArgs,
	}
	cmd.AddCommand(
		newLsCmd(&lsCommander{}),
		newUpCmd(&upCommander{}),
		newDownCmd(&downCommander{}),
		newSSHCmd(&sshCommander{}),
		newExecCmd(&execCommander{}),
		newForwardCmd(&forwardCommander{}),
		newCpCmd(&cpCommander{}),
	)
	return cmd
}

// session is the API client every rentals command builds the same way.
type session struct {
	apiURL string
	client *hyperbolic.Client
	styled bool
}

func (s *session) addFlags(cmd *naja.Command) {
	config.AddAPIURLFlag(cmd, &s.apiURL)
}

// prepare resolves and validates the API URL before reading the key, then
// builds the SDK client. Every rentals call needs a key.
func (s *session) prepare(cmd *naja.Command) error {
	apiURL, err := config.ResolveAPIURL(cmd, s.apiURL)
	if err != nil {
		return err
	}
	if err := client.ValidateBaseURL(apiURL); err != nil {
		return fmt.Errorf("not a valid API URL: %w", err)
	}
	s.apiURL = apiURL
	key, _, err := config.APIKey()
	if err != nil {
		return err
	}
	if key == "" {
		return errors.New("rentals need an API key: run `hb key set`, or set HYPERBOLIC_API_KEY")
	}
	s.client, err = client.New(apiURL, key)
	return err
}

// call runs fn with a spinner when output is styled, and explains a rejected key.
func (s *session) call(ctx context.Context, title string, fn func(context.Context) error) error {
	wrapped := func(ctx context.Context) error {
		err := fn(ctx)
		if hyperbolic.IsUnauthorized(err) {
			return fmt.Errorf("API rejected the API key (HTTP %d); run `hb key` to see which key is in use: %w", hyperbolic.StatusCode(err), err)
		}
		return err
	}
	if s.styled {
		return ui.Spin(ctx, title, wrapped)
	}
	return wrapped(ctx)
}

// get looks up one active rental.
func (s *session) get(ctx context.Context, id string) (hyperbolic.RentalWithStatus, error) {
	var r hyperbolic.RentalWithStatus
	err := s.call(ctx, "Looking up "+id, func(ctx context.Context) (err error) {
		r, err = rental.Get(ctx, s.client, id)
		return err
	})
	return r, err
}

// conn is the flags and state of the commands that reach a rental over SSH.
type conn struct {
	session  session
	node     int
	identity string
	program  string // the resolved path of ssh or scp
}

func (c *conn) addFlags(cmd *naja.Command) {
	c.session.addFlags(cmd)
	flags := cmd.Flags()
	flags.NewVar(&c.node, "node", 0, "which node of a multi-node rental, counting from 0")
	flags.NewVarP(&c.identity, "identity", "i", "", "private key file to connect with, passed to ssh -i")
}

// prepare checks the flags and that program is installed, then builds the client.
func (c *conn) prepare(cmd *naja.Command, program string) error {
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

// endpoint returns where to reach the chosen node of a Running rental.
func (c *conn) endpoint(ctx context.Context, id string) (hyperbolic.SSHEndpoint, error) {
	r, err := c.session.get(ctx, id)
	if err != nil {
		return hyperbolic.SSHEndpoint{}, err
	}
	return rental.Endpoint(r, c.node)
}

// options returns the ssh settings, creating the directory hb keeps rental
// host keys in.
func (c *conn) options(batch bool) (sshcmd.Options, error) {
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

// run runs the resolved program on the command's streams.
func (c *conn) run(cmd *naja.Command, args []string) error {
	return sshcmd.Run(cmd.Context(), c.program, args, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
}

// printJSON writes v as indented JSON.
func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

var marks = map[ui.Tone]string{ui.Muted: "›", ui.Good: "✓", ui.Warn: "!", ui.Bad: "✗"}

// say writes a status line to w. Styled, it starts with a mark in the line's
// tone, and a muted line is faint throughout.
func (s *session) say(w io.Writer, tone ui.Tone, text string) {
	if s.styled {
		if tone == ui.Muted {
			text = ui.Paint(text, ui.Muted)
		}
		text = ui.Paint(marks[tone], tone) + " " + text
	}
	_ = println(w, text)
}

// em highlights part of a status line. lipgloss drops it where colors cannot show.
func em(text string) string {
	return ui.Paint(text, ui.Strong)
}

// println writes to w, dropping colors the destination cannot show.
func println(w io.Writer, text string) error {
	_, err := lipgloss.Fprintln(w, text)
	return err
}

func dollars(cents float64) string {
	return fmt.Sprintf("$%.2f", cents/100)
}

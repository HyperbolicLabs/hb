// Package rentals holds hb rentals (alias hb rent), mapped to the SDK's Rentals service.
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

const rentalsLongDesc = `Rent GPU machines, reach them over SSH, and terminate them. Needs an API
key (hb account key set). SSH commands use the ssh and scp on your PATH.`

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

type session struct {
	apiURL string
	client *hyperbolic.Client
	styled bool
}

func (s *session) addFlags(cmd *naja.Command) {
	config.AddAPIURLFlag(cmd, &s.apiURL)
}

// prepare validates the API URL before reading the key.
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
		return errors.New("rentals need an API key: run `hb account key set`, or set HYPERBOLIC_API_KEY")
	}
	s.client, err = client.New(apiURL, key)
	return err
}

func (s *session) call(ctx context.Context, title string, fn func(context.Context) error) error {
	wrapped := func(ctx context.Context) error {
		err := fn(ctx)
		if hyperbolic.IsUnauthorized(err) {
			return fmt.Errorf("API rejected the API key (HTTP %d); run `hb account key` to see which key is in use: %w", hyperbolic.StatusCode(err), err)
		}
		return err
	}
	if s.styled {
		return ui.Spin(ctx, title, wrapped)
	}
	return wrapped(ctx)
}

func (s *session) get(ctx context.Context, id string) (hyperbolic.RentalWithStatus, error) {
	var r hyperbolic.RentalWithStatus
	err := s.call(ctx, "Looking up "+id, func(ctx context.Context) (err error) {
		r, err = rental.Get(ctx, s.client, id)
		return err
	})
	return r, err
}

// conn is shared by the commands that reach a rental over SSH.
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

func (c *conn) endpoint(ctx context.Context, id string) (hyperbolic.SSHEndpoint, error) {
	r, err := c.session.get(ctx, id)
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

func (c *conn) run(cmd *naja.Command, args []string) error {
	return sshcmd.Run(cmd.Context(), c.program, args, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

var marks = map[ui.Tone]string{ui.Muted: "›", ui.Good: "✓", ui.Warn: "!", ui.Bad: "✗"}

// say writes a status line, with a mark when styled.
func (s *session) say(w io.Writer, tone ui.Tone, text string) {
	if s.styled {
		if tone == ui.Muted {
			text = ui.Paint(text, ui.Muted)
		}
		text = ui.Paint(marks[tone], tone) + " " + text
	}
	_ = println(w, text)
}

func em(text string) string {
	return ui.Paint(text, ui.Strong)
}

func println(w io.Writer, text string) error {
	_, err := lipgloss.Fprintln(w, text)
	return err
}

func dollars(cents float64) string {
	return fmt.Sprintf("$%.2f", cents/100)
}

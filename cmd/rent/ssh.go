package rent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os/exec"
	"regexp"
	"strconv"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"
)

const sshShort = "Connect to a GPU rental using OpenSSH"
const sshLong = `Run the local OpenSSH client with the rental's structured endpoint and
normal host-key checking. Use the one-based --endpoint number from rent show
when more than one endpoint is available.`

type sshCommander struct {
	rentalTarget
	endpoint int
	connect  func(context.Context, io.Reader, io.Writer, io.Writer, []string) error
}

// NewSSHCmd creates the OpenSSH wrapper.
func NewSSHCmd() *naja.Command { return newSSHCmd(&sshCommander{connect: openSSH}) }

func newSSHCmd(c *sshCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "ssh RENTAL_ID", Short: sshShort, Long: sshLong, Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error { return c.prepare(cmd, args[0]) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddConnectionFlag(cmd)
	cmd.Flags().NewVar(&c.endpoint, "endpoint", 0, "one-based endpoint number from rent show")
	return cmd
}

func (c *sshCommander) prepare(cmd *naja.Command, id string) error {
	cmd.SilenceErrors = false
	if cmd.Flags().Changed("endpoint") && c.endpoint < 1 {
		return errors.New("--endpoint must be a positive number from `hb rent show`")
	}
	return c.rentalTarget.prepare(cmd, id)
}

func (c *sshCommander) run(cmd *naja.Command) error {
	r, err := c.active(cmd.Context())
	if err != nil {
		return err
	}
	if len(r.SSHEndpoints) == 0 {
		return fmt.Errorf("rental %q has no SSH endpoints yet; check `hb rent show` or `hb rent wait`", c.id)
	}
	endpoint := c.endpoint
	if endpoint == 0 {
		if len(r.SSHEndpoints) > 1 {
			return fmt.Errorf("rental %q has multiple SSH endpoints; select --endpoint from `hb rent show`", c.id)
		}
		endpoint = 1
	}
	if endpoint > len(r.SSHEndpoints) {
		return fmt.Errorf("--endpoint must be between 1 and %d", len(r.SSHEndpoints))
	}
	args, err := sshArgs(r.SSHEndpoints[endpoint-1])
	if err != nil {
		return err
	}
	err = c.connect(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr(), args)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		cmd.SilenceErrors = true // OpenSSH already wrote diagnostics to its stderr.
	}
	return err
}

var sshUser = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)
var dnsName = regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)*[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.?$`)

func sshArgs(ep hyperbolic.SSHEndpoint) ([]string, error) {
	addr, err := netip.ParseAddr(ep.Host)
	ip := err == nil && addr.Zone() == ""
	if (!ip && (len(ep.Host) > 253 || !dnsName.MatchString(ep.Host))) || !sshUser.MatchString(ep.User) || ep.Port < 1 || ep.Port > 65535 {
		return nil, errors.New("API returned an invalid SSH host, user or port; refusing to launch OpenSSH")
	}
	// Restrict even non-flag arguments: OpenSSH config can expand host/user tokens in a ProxyCommand.
	return []string{"-p", strconv.Itoa(ep.Port), "-l", ep.User, "--", ep.Host}, nil
}

func openSSH(ctx context.Context, in io.Reader, out, errw io.Writer, args []string) error {
	child := exec.CommandContext(ctx, "ssh", args...)
	child.Stdin, child.Stdout, child.Stderr = in, out, errw
	return child.Run()
}

package rentals

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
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

const (
	defaultWaitTimeout  = 15 * time.Minute
	defaultPollInterval = 5 * time.Second
)

type waitCommander struct {
	session rentalcmd.Session
	output  command.Output
	probe   sshWait
}

// NewWaitCmd creates the wait command.
func NewWaitCmd() *naja.Command { return newWaitCmd(&waitCommander{}) }

func newWaitCmd(cmder *waitCommander) *naja.Command {
	if cmder.probe.pollInterval == 0 {
		cmder.probe.pollInterval = defaultPollInterval
	}
	if cmder.probe.ready == nil {
		cmder.probe.ready = sshcmd.Ready
	}
	cmd := &naja.Command{
		Use:   "wait ID",
		Short: waitShortDesc,
		Long:  waitLongDesc,
		Example: `  hb wait r_7kd2
  hb wait r_7kd2 --timeout 5m`,
		Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error {
			return cmder.prepare(cmd, args[0])
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args[0])
		},
	}
	cmder.session.AddFlags(cmd)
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
	if err := c.session.Prepare(cmd); err != nil {
		return err
	}
	c.session.Styled = !c.output.JSON() && ui.Styled(cmd.ErrOrStderr())
	return nil
}

func (c *waitCommander) run(cmd *naja.Command, id string) error {
	errw := cmd.ErrOrStderr()
	r, err := c.probe.waitReady(cmd.Context(), &c.session, errw, id)
	if err != nil {
		return err
	}
	quotedID := sshcmd.Quote([]string{id})
	c.session.Say(errw, ui.Good, "Ready. Connect: "+em("hb ssh "+quotedID)+"    End rental: "+em("hb terminate "+quotedID))
	if c.output.JSON() {
		return command.WriteJSON(cmd, r)
	}
	return println(cmd.OutOrStdout(), id)
}

type sshWait struct {
	timeout      time.Duration
	pollInterval time.Duration
	ready        func(context.Context, hyperbolic.SSHEndpoint) bool
}

func (w sshWait) waitReady(parent context.Context, s *rentalcmd.Session, errw io.Writer, id string) (hyperbolic.RentalWithStatus, error) {
	ctx, cancel := context.WithTimeout(parent, w.timeout)
	defer cancel()

	s.Say(errw, ui.Muted, fmt.Sprintf("Waiting for SSH on rental %s.", id))
	var last hyperbolic.RentalStatus
	for ctx.Err() == nil {
		r, err := rental.Get(ctx, s.Client, id)
		if ctx.Err() != nil {
			break
		}
		switch {
		case errors.Is(err, rental.ErrEnded):
			return r, fmt.Errorf("rental %s ended before it accepted SSH: %w", id, err)
		case hyperbolic.IsUnauthorized(err):
			return r, fmt.Errorf("API rejected the API key (HTTP %d); run `hb account key` to see which key is in use: %w", hyperbolic.StatusCode(err), err)
		case hyperbolic.IsNotFound(err), permanentWaitError(err):
			return r, err
		case err != nil:
			s.Say(errw, ui.Warn, fmt.Sprintf("%v; retrying in %s", err, w.pollInterval))
		default:
			if r.Status != last {
				s.Say(errw, ui.Muted, fmt.Sprintf("%s is %s.", id, r.Status))
				last = r.Status
			}
			switch r.Status {
			case hyperbolic.RentalStatusFailed, hyperbolic.RentalStatusTerminating, hyperbolic.RentalStatusTerminated:
				return r, fmt.Errorf("rental %s is %s, so it will not accept SSH", id, r.Status)
			case hyperbolic.RentalStatusRunning:
				if len(r.SSHEndpoints) > 0 && len(r.SSHEndpoints) >= len(r.Nodes) && w.allReady(ctx, r.SSHEndpoints) {
					return r, nil
				}
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(w.pollInterval):
		}
	}

	quotedID := sshcmd.Quote([]string{id})
	next := fmt.Sprintf("rental %s may still be billing. Check: hb status %s    Wait again: hb wait %s    End: hb terminate %s", id, quotedID, quotedID, quotedID)
	if err := parent.Err(); err != nil {
		return hyperbolic.RentalWithStatus{}, fmt.Errorf("stopped waiting (%w); %s", err, next)
	}
	return hyperbolic.RentalWithStatus{}, fmt.Errorf("rental %s did not accept SSH within %s (%w); %s", id, w.timeout, ctx.Err(), next)
}

func permanentWaitError(err error) bool {
	// Timeouts and rate limits can clear on a later poll; other 4xx errors cannot.
	code := hyperbolic.StatusCode(err)
	return code >= 400 && code < 500 && code != 408 && !hyperbolic.IsRateLimited(err)
}

func (w sshWait) allReady(ctx context.Context, endpoints []hyperbolic.SSHEndpoint) bool {
	for _, ep := range endpoints {
		if ctx.Err() != nil || !w.ready(ctx, ep) {
			return false
		}
	}
	return ctx.Err() == nil
}

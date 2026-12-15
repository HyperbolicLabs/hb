package rentalcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

// DefaultWaitTimeout is the default for rent --wait and wait.
const DefaultWaitTimeout = 15 * time.Minute

const defaultPollInterval = 5 * time.Second

// SSHWait polls a rental until every node answers with an SSH banner.
type SSHWait struct {
	Timeout      time.Duration
	PollInterval time.Duration
	Ready        func(context.Context, hyperbolic.SSHEndpoint) bool
}

// SetDefaults selects the normal poll interval and SSH probe unless overridden.
func (w *SSHWait) SetDefaults() {
	if w.PollInterval == 0 {
		w.PollInterval = defaultPollInterval
	}
	if w.Ready == nil {
		w.Ready = sshcmd.Ready
	}
}

// Wait returns the ready rental, a permanent lookup error, or a timeout or cancellation hint.
func (w SSHWait) Wait(parent context.Context, s *Session, errw io.Writer, id string) (hyperbolic.RentalWithStatus, error) {
	ctx, cancel := context.WithTimeout(parent, w.Timeout)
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
			return r, rejectedKeyError(err)
		case hyperbolic.IsNotFound(err), permanentWaitError(err):
			return r, err
		case err != nil:
			s.Say(errw, ui.Warn, fmt.Sprintf("%v; retrying in %s", err, w.PollInterval))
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
		case <-time.After(w.PollInterval):
		}
	}

	quotedID := sshcmd.Quote([]string{id})
	next := fmt.Sprintf("rental %s may still be billing. Check: hb status %s    Wait again: hb wait %s    End: hb terminate %s", id, quotedID, quotedID, quotedID)
	if err := parent.Err(); err != nil {
		return hyperbolic.RentalWithStatus{}, fmt.Errorf("stopped waiting (%w); %s", err, next)
	}
	return hyperbolic.RentalWithStatus{}, fmt.Errorf("rental %s did not accept SSH within %s (%w); %s", id, w.Timeout, ctx.Err(), next)
}

func permanentWaitError(err error) bool {
	// Timeouts and rate limits can clear on a later poll; other 4xx errors cannot.
	code := hyperbolic.StatusCode(err)
	return code >= 400 && code < 500 && code != 408 && !hyperbolic.IsRateLimited(err)
}

func (w SSHWait) allReady(ctx context.Context, endpoints []hyperbolic.SSHEndpoint) bool {
	for _, ep := range endpoints {
		if ctx.Err() != nil || !w.Ready(ctx, ep) {
			return false
		}
	}
	return ctx.Err() == nil
}

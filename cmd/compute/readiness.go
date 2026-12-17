package compute

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/rental"
	auth "github.com/HyperbolicLabs/hb/internal/session"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

// defaultWaitTimeout is the default for compute rent --wait and compute wait.
const defaultWaitTimeout = 15 * time.Minute

const defaultPollInterval = 5 * time.Second

// sshWait polls a machine until every node answers with an SSH banner.
type sshWait struct {
	timeout      time.Duration
	pollInterval time.Duration
	ready        func(context.Context, hyperbolic.SSHEndpoint) bool
}

// setDefaults selects the normal poll interval and SSH probe unless overridden.
func (w *sshWait) setDefaults() {
	if w.pollInterval == 0 {
		w.pollInterval = defaultPollInterval
	}
	if w.ready == nil {
		w.ready = sshcmd.Ready
	}
}

// wait returns the ready machine, a permanent lookup error, or a timeout or cancellation hint.
func (w sshWait) wait(parent context.Context, s *session, errw io.Writer, id string) (hyperbolic.RentalWithStatus, error) {
	ctx, cancel := context.WithTimeout(parent, w.timeout)
	defer cancel()

	s.say(errw, ui.Muted, fmt.Sprintf("Waiting for SSH on machine %s.", id))
	var last hyperbolic.RentalStatus
	for ctx.Err() == nil {
		r, err := rental.Get(ctx, s.client, id)
		if ctx.Err() != nil {
			break
		}
		switch {
		case errors.Is(err, rental.ErrEnded):
			return r, fmt.Errorf("machine %s ended before it accepted SSH: %w", id, err)
		case errors.Is(err, auth.ErrLoginRequired), errors.Is(err, auth.ErrLoginChanged):
			return r, client.RequestError(err)
		case hyperbolic.IsUnauthorized(err):
			return r, rejectedCredentialError(err)
		case hyperbolic.IsNotFound(err), permanentWaitError(err):
			return r, err
		case err != nil:
			s.say(errw, ui.Warn, fmt.Sprintf("%v; retrying in %s", err, w.pollInterval))
		default:
			if r.Status != last {
				s.say(errw, ui.Muted, fmt.Sprintf("%s is %s.", id, r.Status))
				last = r.Status
			}
			switch r.Status {
			case hyperbolic.RentalStatusFailed, hyperbolic.RentalStatusTerminating, hyperbolic.RentalStatusTerminated:
				return r, fmt.Errorf("machine %s is %s, so it will not accept SSH", id, r.Status)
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
	next := fmt.Sprintf("machine %s may still be billing. Check: hb compute show %s    Wait again: hb compute wait %s    End: hb compute terminate %s", id, quotedID, quotedID, quotedID)
	if err := parent.Err(); err != nil {
		return hyperbolic.RentalWithStatus{}, fmt.Errorf("stopped waiting (%w); %s", err, next)
	}
	return hyperbolic.RentalWithStatus{}, fmt.Errorf("machine %s did not accept SSH within %s (%w); %s", id, w.timeout, ctx.Err(), next)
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

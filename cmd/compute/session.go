package compute

import (
	"context"
	"errors"
	"fmt"
	"io"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

// session prepares an API client and presents rental lookups and actions.
type session struct {
	apiURL  string
	client  *hyperbolic.Client
	account config.Account
	styled  bool
}

// addFlags registers the API endpoint and account selector.
func (s *session) addFlags(cmd *naja.Command) {
	config.AddAPIURLFlag(cmd, &s.apiURL)
	config.AddContextFlag(cmd)
}

// prepare validates the API URL before loading credentials.
func (s *session) prepare(cmd *naja.Command) error {
	resolved, err := s.resolve(cmd)
	if err != nil {
		return err
	}
	return resolved.Ready(cmd.Context())
}

func (s *session) resolve(cmd *naja.Command) (client.Resolved, error) {
	s.client, s.account = nil, config.Account{}
	selector, err := config.ContextFlag(cmd)
	if err != nil {
		return client.Resolved{}, err
	}
	apiURL, err := config.ResolveAPIURL(cmd, s.apiURL)
	if err != nil {
		return client.Resolved{}, err
	}
	resolved, err := client.ResolveContext(apiURL, client.AuthRequired, selector)
	if errors.Is(err, client.ErrNoCredential) {
		return client.Resolved{}, errors.New("compute commands require a credential: " + credentialHint)
	}
	if err != nil {
		return client.Resolved{}, err
	}
	s.apiURL, s.client, s.account = apiURL, resolved.Client, resolved.Account
	return resolved, nil
}

func (s *session) accountNote() string {
	if s.account.ID() == "" {
		return ""
	}
	return "\nAccount: " + s.account.Label()
}

// call runs an API action, with a spinner and an unauthorized-credential hint.
func (s *session) call(ctx context.Context, title string, fn func(context.Context) error) error {
	wrapped := func(ctx context.Context) error {
		err := client.RequestError(fn(ctx))
		if hyperbolic.IsUnauthorized(err) {
			return rejectedCredentialError(err)
		}
		return err
	}
	if s.styled {
		return ui.Spin(ctx, title, wrapped)
	}
	return wrapped(ctx)
}

func rejectedCredentialError(err error) error {
	return fmt.Errorf("API rejected the credential (HTTP %d); run `hb account key` to see which credential is in use: %w", hyperbolic.StatusCode(err), err)
}

// get looks up a rental by ID.
func (s *session) get(ctx context.Context, id string) (hyperbolic.RentalWithStatus, error) {
	var r hyperbolic.RentalWithStatus
	err := s.call(ctx, "Looking up "+id, func(ctx context.Context) (err error) {
		r, err = rental.Get(ctx, s.client, id)
		return err
	})
	return r, err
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
	_ = printLine(w, text)
}

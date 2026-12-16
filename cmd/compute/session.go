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
	apiURL string
	client *hyperbolic.Client
	styled bool
}

// addFlags registers the rental API URL flag.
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
		return errors.New("compute commands require an API key: run `hb account key set`, or set HYPERBOLIC_API_KEY")
	}
	s.client, err = client.New(apiURL, key)
	return err
}

// call runs an API action, with a spinner and an unauthorized-key hint.
func (s *session) call(ctx context.Context, title string, fn func(context.Context) error) error {
	wrapped := func(ctx context.Context) error {
		err := fn(ctx)
		if hyperbolic.IsUnauthorized(err) {
			return rejectedKeyError(err)
		}
		return err
	}
	if s.styled {
		return ui.Spin(ctx, title, wrapped)
	}
	return wrapped(ctx)
}

func rejectedKeyError(err error) error {
	return fmt.Errorf("API rejected the API key (HTTP %d); run `hb account key` to see which key is in use: %w", hyperbolic.StatusCode(err), err)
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

// Package rentalcmd shares rental API and SSH setup across commands.
package rentalcmd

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

// Session prepares an API client and presents rental lookups and actions.
type Session struct {
	apiURL string
	Client *hyperbolic.Client
	Styled bool
}

// AddFlags registers the rental API URL flag.
func (s *Session) AddFlags(cmd *naja.Command) {
	config.AddAPIURLFlag(cmd, &s.apiURL)
}

// Prepare validates the API URL before reading the key.
func (s *Session) Prepare(cmd *naja.Command) error {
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
	s.Client, err = client.New(apiURL, key)
	return err
}

// Call runs an API action, with a spinner and an unauthorized-key hint.
func (s *Session) Call(ctx context.Context, title string, fn func(context.Context) error) error {
	wrapped := func(ctx context.Context) error {
		err := fn(ctx)
		if hyperbolic.IsUnauthorized(err) {
			return rejectedKeyError(err)
		}
		return err
	}
	if s.Styled {
		return ui.Spin(ctx, title, wrapped)
	}
	return wrapped(ctx)
}

func rejectedKeyError(err error) error {
	return fmt.Errorf("API rejected the API key (HTTP %d); run `hb account key` to see which key is in use: %w", hyperbolic.StatusCode(err), err)
}

// Get looks up a rental by ID.
func (s *Session) Get(ctx context.Context, id string) (hyperbolic.RentalWithStatus, error) {
	var r hyperbolic.RentalWithStatus
	err := s.Call(ctx, "Looking up "+id, func(ctx context.Context) (err error) {
		r, err = rental.Get(ctx, s.Client, id)
		return err
	})
	return r, err
}

var marks = map[ui.Tone]string{ui.Muted: "›", ui.Good: "✓", ui.Warn: "!", ui.Bad: "✗"}

// Say writes a status line, with a mark when styled.
func (s *Session) Say(w io.Writer, tone ui.Tone, text string) {
	if s.Styled {
		if tone == ui.Muted {
			text = ui.Paint(text, ui.Muted)
		}
		text = ui.Paint(marks[tone], tone) + " " + text
	}
	_ = PrintLine(w, text)
}

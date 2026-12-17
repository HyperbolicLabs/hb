package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/session"
)

// AuthPolicy controls credential selection, never HTTP retries.
type AuthPolicy uint8

const (
	AuthRequired   AuthPolicy = iota
	AuthOptional              // Public endpoint; the caller decides whether to retry anonymously.
	AuthCachedOnly            // Completion must not start an exchange or change config.
)

var ErrNoCredential = errors.New("no credential; run `hb login` (or `hb account key set`, or set HYPERBOLIC_API_KEY)")

// Resolved pins a command to the key or login selected during preparation.
type Resolved struct {
	Client    *hyperbolic.Client
	Anonymous bool
	loginID   string
}

// UsesSession distinguishes a saved login from a deliberately supplied API key.
func (r Resolved) UsesSession() bool { return r.loginID != "" }

// Ready refreshes a saved login after local validation, before prompting or
// starting the SDK request timeout. The transport rechecks it on every call.
func (r Resolved) Ready(ctx context.Context) error {
	if !r.UsesSession() {
		return nil
	}
	_, err := session.Token(ctx, r.loginID)
	return err
}

// Resolve validates the API URL before reading credentials. Environment and
// saved API keys take precedence over a Clerk login. No network I/O here.
func Resolve(baseURL string, policy AuthPolicy) (Resolved, error) {
	if err := ValidateBaseURL(baseURL); err != nil {
		return Resolved{}, fmt.Errorf("not a valid API URL: %w", err)
	}
	key, _, err := config.APIKey()
	if err != nil {
		return Resolved{}, err
	}
	if key == "" {
		s, err := config.LoadSession()
		if err != nil {
			return Resolved{}, err
		}
		if s != nil && policy != AuthCachedOnly {
			transport := sessionTransport{base: http.DefaultTransport, loginID: s.LoginID}
			c, err := newSDK(baseURL, "", transport)
			return Resolved{Client: c, loginID: s.LoginID}, err
		}
		if s != nil {
			key = session.CachedToken(s)
		}
	}
	if key == "" && policy != AuthOptional {
		return Resolved{}, ErrNoCredential
	}
	c, err := New(baseURL, key)
	return Resolved{Client: c, Anonymous: key == ""}, err
}

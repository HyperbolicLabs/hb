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

type accessToken func(context.Context) (string, error)

// Resolved pins a command to the key or grant selected during preparation.
type Resolved struct {
	Client    *hyperbolic.Client
	Anonymous bool
	Account   config.Account
	token     accessToken
}

func (r Resolved) UsesSession() bool { return r.token != nil }
func (r Resolved) HasContext() bool  { return r.Account.ID() != "" }

// Ready refreshes sign-in before prompting or starting the SDK request timeout.
// The transport rechecks the same grant on every call.
func (r Resolved) Ready(ctx context.Context) error {
	if !r.UsesSession() {
		return nil
	}
	_, err := r.token(ctx)
	return err
}

func newResolved(baseURL string, token accessToken, account config.Account) (Resolved, error) {
	transport := sessionTransport{base: http.DefaultTransport, token: token}
	c, err := newSDK(baseURL, "", transport)
	return Resolved{Client: c, Account: account, token: token}, err
}

func Resolve(baseURL string, policy AuthPolicy) (Resolved, error) {
	return ResolveContext(baseURL, policy, "")
}

// ResolveContext validates the URL before touching credentials. It does no I/O
// other than config reads, and never silently ignores an explicit selector.
func ResolveContext(baseURL string, policy AuthPolicy, selector string) (Resolved, error) {
	apiURL, err := AccountEndpoint(baseURL)
	if err != nil {
		return Resolved{}, err
	}
	key, source, err := config.APIKey()
	if err != nil {
		return Resolved{}, err
	}
	if key != "" && selector != "" {
		return Resolved{}, ActiveKeyError(source)
	}
	if key == "" {
		a, err := config.LoadAccounts(apiURL)
		if err != nil {
			return Resolved{}, err
		}
		if selector != "" || a.Active != "" || len(a.Grants) != 0 {
			id, err := a.Select(selector)
			if err != nil {
				return Resolved{}, err
			}
			g := a.Grants[id]
			if g == nil || g.LoginID == "" {
				return Resolved{}, fmt.Errorf("selected account %q needs authorization; run `hb login --personal` or `hb login --orgs`", id)
			}
			if g.APIURL != apiURL || g.Account.ID() != id || g.UserID == "" {
				return Resolved{}, errors.New("saved grant has an invalid account binding; sign in again")
			}
			if policy != AuthCachedOnly {
				return newResolved(apiURL, func(ctx context.Context) (string, error) { return accountToken(ctx, apiURL, id, g.LoginID) }, g.Account)
			}
			if !g.Verified {
				return Resolved{}, ErrNoCredential
			}
			key = session.CachedToken(g)
		} else {
			s, err := config.LoadSession()
			if err != nil {
				return Resolved{}, err
			}
			if LegacyAt(s, apiURL) {
				if policy != AuthCachedOnly {
					return newResolved(apiURL, func(ctx context.Context) (string, error) { return session.Token(ctx, s.LoginID) }, config.Account{})
				}
				key = session.CachedToken(s)
			} else if s != nil && policy == AuthRequired {
				return Resolved{}, errors.New("the saved sign-in is not bound to this API endpoint; run `hb login --api-url` with this endpoint")
			}
		}
	}
	if key == "" && policy != AuthOptional {
		return Resolved{}, ErrNoCredential
	}
	c, err := New(apiURL, key)
	return Resolved{Client: c, Anonymous: key == ""}, err
}

// ActiveKeyError reports why selecting an OAuth context would be misleading.
func ActiveKeyError(source config.Source) error {
	if source == config.SourceEnv {
		return errors.New("HYPERBOLIC_API_KEY is active; unset it before selecting a sign-in context")
	}
	return errors.New("a saved API key is active; run `hb account key remove` before selecting a sign-in context")
}

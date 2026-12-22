package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/session"
)

type captureKey struct{}

type accountCaptureTransport struct{ http.RoundTripper }

type capturedBody struct {
	io.Reader
	io.Closer
}

func (t accountCaptureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.RoundTripper.RoundTrip(req)
	buf, _ := req.Context().Value(captureKey{}).(*bytes.Buffer)
	if err == nil && buf != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		// Let the SDK own response bounds, status handling, and decoding.
		resp.Body = capturedBody{Reader: io.TeeReader(resp.Body, buf), Closer: resp.Body}
	}
	return resp, err
}

// CurrentAccount projects the additive field until the generated SDK has it,
// without dropping any fields from whoami --json or making a second request.
func CurrentAccount(ctx context.Context, c *hyperbolic.Client) (*hyperbolic.CurrentUser, config.Account, json.RawMessage, error) {
	var raw bytes.Buffer
	user, err := c.Users.Me(context.WithValue(ctx, captureKey{}, &raw))
	if err != nil {
		return nil, config.Account{}, nil, err
	}
	var result struct {
		Account config.Account `json:"accountContext"`
	}
	if err := json.Unmarshal(raw.Bytes(), &result); err != nil {
		return nil, config.Account{}, nil, fmt.Errorf("read effective account: %w", err)
	}
	return user, result.Account, raw.Bytes(), nil
}

// AccountEndpoint scopes stored grants to an endpoint, including any base path.
func AccountEndpoint(raw string) (string, error) {
	if err := ValidateBaseURL(raw); err != nil {
		return "", fmt.Errorf("not a valid API URL: %w", err)
	}
	return strings.TrimRight(strings.TrimSpace(raw), "/"), nil
}

// LegacyStoredAt identifies the local slot to replace or clear, not whether it
// is safe to send that credential to this API.
func LegacyStoredAt(g *config.Session, apiURL string) bool {
	return g != nil && (g.APIURL == apiURL || (g.APIURL == "" && apiURL == hyperbolic.DefaultBaseURL))
}

// LegacyAt permits a legacy credential only against its recorded endpoint, or
// against production if the old credential used our built-in production app.
func LegacyAt(g *config.Session, apiURL string) bool {
	return LegacyStoredAt(g, apiURL) && (g.APIURL != "" || g.BuiltInIssuer())
}

// InspectGrant uses the candidate token itself, bypassing saved and env keys.
func InspectGrant(ctx context.Context, apiURL, token string) (*hyperbolic.CurrentUser, config.Account, error) {
	c, err := New(apiURL, token)
	if err != nil {
		return nil, config.Account{}, err
	}
	user, account, _, err := CurrentAccount(ctx, c)
	if err != nil {
		return nil, config.Account{}, err
	}
	if user.ID == "" || account.ID() == "" {
		return nil, config.Account{}, errors.New("API did not confirm the effective account; use an API that supports account contexts")
	}
	return user, account, nil
}

func verifyGrant(ctx context.Context, apiURL, id string, g *config.Session) (config.Account, error) {
	if g.APIURL != apiURL || g.Account.ID() != id || g.UserID == "" {
		return config.Account{}, errors.New("saved grant has an invalid account binding; sign in again")
	}
	user, account, err := InspectGrant(ctx, apiURL, g.AccessToken)
	if err != nil {
		return config.Account{}, err
	}
	if user.ID != g.UserID || account.ID() != id {
		return config.Account{}, errors.New("saved grant no longer matches its verified account; run `hb login` in the intended mode again")
	}
	err = session.UpdateAccountGrant(ctx, apiURL, id, func(current *config.Session) (*config.Session, error) {
		if current == nil || current.LoginID != g.LoginID || current.AccessToken != g.AccessToken {
			return nil, session.ErrLoginChanged
		}
		if current.Verified && current.Account.Label() == account.Label() {
			return current, nil
		}
		updated := *current
		updated.Verified, updated.Account = true, account
		return &updated, nil
	})
	return account, err
}

// CheckGrant rechecks a saved context with the API (used by list and use).
func CheckGrant(ctx context.Context, apiURL, id, loginID string) (config.Account, error) {
	g, err := session.AccountGrant(ctx, apiURL, id, loginID)
	if err != nil {
		return config.Account{}, err
	}
	return verifyGrant(ctx, apiURL, id, g)
}

func accountToken(ctx context.Context, apiURL, id, loginID string) (string, error) {
	g, err := session.AccountGrant(ctx, apiURL, id, loginID)
	if err != nil {
		return "", err
	}
	if g.APIURL != apiURL || g.Account.ID() != id || g.UserID == "" {
		return "", errors.New("saved grant has an invalid account binding; sign in again")
	}
	if !g.Verified {
		if _, err := verifyGrant(ctx, apiURL, id, g); err != nil {
			return "", err
		}
	}
	return g.AccessToken, nil
}

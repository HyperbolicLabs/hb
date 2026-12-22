// Package session resolves and refreshes the saved Clerk login.
package session

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/oidc"
)

// Refresh slightly before expiry so a request in flight does not race exp.
const skew = 30 * time.Second

var (
	ErrLoginRequired = errors.New("sign-in was removed, revoked or expired; run `hb login` again")
	ErrLoginChanged  = errors.New("saved sign-in changed; run the command again to use the new sign-in")
	ErrRefresh       = errors.New("could not refresh the saved sign-in")
)

// Token follows refreshes of one login, never a replacement login. Check
// twice: another process may sign in or out while we wait for the lock.
func Token(ctx context.Context, loginID string) (string, error) {
	s, err := usable(ctx, loginID, config.LoadSession, config.UpdateSession)
	if err != nil {
		return "", err
	}
	return s.AccessToken, nil
}

type updateSession func(context.Context, func(*config.Session) (*config.Session, error)) error

// AccountGrant refreshes the pinned grant, never whichever account is now active.
func AccountGrant(ctx context.Context, apiURL, id, loginID string) (*config.Session, error) {
	load := func() (*config.Session, error) { a, err := config.LoadAccounts(apiURL); return a.Grants[id], err }
	return usable(ctx, loginID, load, func(ctx context.Context, change func(*config.Session) (*config.Session, error)) error {
		return UpdateAccountGrant(ctx, apiURL, id, change)
	})
}

func UpdateAccountGrant(ctx context.Context, apiURL, id string, change func(*config.Session) (*config.Session, error)) error {
	return config.UpdateAccounts(ctx, apiURL, func(a *config.Accounts, _ **config.Session) (bool, error) {
		old := a.Grants[id]
		next, err := change(old)
		if err != nil || old == next {
			return false, err
		}
		if next == nil {
			delete(a.Grants, id)
		} else {
			a.Grants[id] = next
		}
		return true, nil
	})
}

func usable(ctx context.Context, loginID string, load func() (*config.Session, error), update updateSession) (*config.Session, error) {
	s, err := load()
	if err != nil {
		return nil, err
	}
	if err := checkLogin(s, loginID); err != nil {
		return nil, err
	}
	if CachedToken(s) != "" {
		return s, nil
	}
	var result *config.Session
	var revoked error
	err = update(ctx, func(current *config.Session) (*config.Session, error) {
		if err := checkLogin(current, loginID); err != nil {
			return nil, err
		}
		if CachedToken(current) != "" {
			result = current
			return current, nil
		}
		updated, err := refresh(ctx, current)
		if oidc.InvalidGrant(err) {
			// Commit deletion of only the rejected grant, then return the error.
			revoked = fmt.Errorf("%w: %w", ErrLoginRequired, err)
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		result = updated
		return updated, nil
	})
	if err != nil {
		return nil, err
	}
	if revoked != nil {
		return nil, revoked
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func checkLogin(s *config.Session, loginID string) error {
	if s == nil {
		return ErrLoginRequired
	}
	if s.LoginID != loginID {
		return ErrLoginChanged
	}
	return nil
}

// CachedToken returns an already usable credential without network or disk I/O.
func CachedToken(s *config.Session) string {
	if s.ExpiresAt <= time.Now().Add(skew).Unix() {
		return ""
	}
	return s.AccessToken
}

func discover(ctx context.Context, s *config.Session) (*oidc.Client, oidc.Endpoints, error) {
	if s.ClientID == "" {
		return nil, oidc.Endpoints{}, errors.New("sign-in has no client ID; run `hb login` again")
	}
	c := oidc.New(s.ClientID)
	endpoints, err := c.Discover(ctx, s.Issuer)
	return c, endpoints, err
}

func refresh(ctx context.Context, s *config.Session) (*config.Session, error) {
	if s.RefreshToken == "" {
		return nil, ErrLoginRequired
	}
	c, endpoints, err := discover(ctx, s)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRefresh, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Once Clerk accepts the exchange the old token is spent. Give the
	// exchange its own bounded deadline and save the pair even on Ctrl-C.
	exchange, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	tokens, err := c.Refresh(exchange, endpoints.TokenEndpoint, s.RefreshToken)
	if oidc.InvalidGrant(err) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRefresh, err)
	}
	updated := *s
	updated.Verified = false
	if err := applyTokens(&updated, tokens); err != nil {
		return nil, fmt.Errorf("could not renew sign-in; run `hb login` again: %w", err)
	}
	return &updated, nil
}

// Revoke asks the saved issuer to revoke the refresh token after local removal.
func Revoke(ctx context.Context, s *config.Session) error {
	if s.RefreshToken == "" {
		return nil
	}
	c, endpoints, err := discover(ctx, s)
	if err != nil {
		return err
	}
	return c.Revoke(ctx, endpoints.RevocationEndpoint, s.RefreshToken)
}

// FromTokens builds the persisted session from a fresh login response.
func FromTokens(issuer, clientID string, tokens oidc.Tokens) (*config.Session, error) {
	if tokens.RefreshToken == "" {
		return nil, errors.New("the sign-in issuer did not issue a refresh token; it must allow offline access")
	}
	s := &config.Session{LoginID: rand.Text(), Issuer: issuer, ClientID: clientID}
	if err := applyTokens(s, tokens); err != nil {
		return nil, err
	}
	return s, nil
}

func applyTokens(s *config.Session, t oidc.Tokens) error {
	// Claims are hints for local display and refresh scheduling, never proof
	// of identity or permission to perform an API action.
	claims, claimsErr := oidc.ParseClaims(t.AccessToken)
	now := time.Now().Unix()
	exp := claims.ExpiresAt
	if t.ExpiresIn > 0 && t.ExpiresIn <= math.MaxInt64-now {
		if fromResponse := now + t.ExpiresIn; exp == 0 || fromResponse < exp {
			exp = fromResponse
		}
	}
	if exp <= now {
		return errors.New("the sign-in issuer returned an expired token or no token expiry")
	}
	s.AccessToken, s.ExpiresAt = t.AccessToken, exp
	if t.RefreshToken != "" {
		s.RefreshToken = t.RefreshToken
	}
	if claimsErr == nil {
		applyIdentity(s, claims)
		s.OrgID = claims.OrgID
		s.Orgs = nil
		for _, o := range claims.GrantedOrgs {
			s.Orgs = append(s.Orgs, config.OrgGrant{ID: o.ID, Name: o.Name})
		}
	}
	if id, err := oidc.ParseClaims(t.IDToken); err == nil {
		applyIdentity(s, id)
		// Clerk's opaque access tokens have no locally readable claims.
		if claimsErr != nil && id.OrgID != "" {
			s.OrgID = id.OrgID
		}
	}
	return nil
}

func applyIdentity(s *config.Session, claims oidc.Claims) {
	if claims.Subject != "" {
		s.Subject = claims.Subject
	}
	if claims.Email != "" {
		s.Email = claims.Email
	}
}

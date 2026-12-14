// Package session resolves and refreshes the saved Clerk login.
package session

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/oidc"
)

// Refresh slightly before expiry so a request in flight does not race exp.
const skew = 30 * time.Second

// Token returns an access token, refreshing it before expiry. Refresh is
// serialized with config writes so concurrent hb processes cannot redeem the
// same rotating token twice, or restore a session that logout removed.
func Token(ctx context.Context) (string, error) {
	s, err := config.LoadSession()
	if err != nil {
		return "", err
	}
	if s == nil {
		return "", errors.New("no saved sign-in; run `hb login` again")
	}
	if usable(s) {
		return s.AccessToken, nil
	}
	var token string
	err = config.UpdateSession(ctx, func(current *config.Session) (*config.Session, error) {
		if current == nil {
			return nil, errors.New("sign-in was removed; run `hb login` again")
		}
		// Another process may have refreshed (or signed in) while we waited.
		if usable(current) {
			token = current.AccessToken
			return current, nil
		}
		updated, err := refresh(ctx, current)
		if err != nil {
			return nil, err
		}
		token = updated.AccessToken
		return updated, nil
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func usable(s *config.Session) bool {
	return s.AccessToken != "" && s.ExpiresAt > time.Now().Add(skew).Unix()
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
		return nil, errors.New("sign-in cannot refresh; run `hb login` again")
	}
	c, endpoints, err := discover(ctx, s)
	if err != nil {
		return nil, err
	}
	tokens, err := c.Refresh(ctx, endpoints.TokenEndpoint, s.RefreshToken)
	if err != nil {
		if oidc.InvalidGrant(err) {
			return nil, fmt.Errorf("sign-in was revoked or expired; run `hb login` again: %w", err)
		}
		return nil, err
	}
	updated := *s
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
	s := &config.Session{Issuer: issuer, ClientID: clientID}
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

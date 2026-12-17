// Package oidc talks to the Clerk OAuth endpoints: discovery, the token
// endpoint's three grants, and revocation. It never verifies signatures —
// tokens arrive over TLS straight from the issuer, and the Hyperbolic API
// verifies them again on every request.
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Scopes is what hb asks for: identity plus org selection plus offline refresh.
const Scopes = "openid profile email offline_access user:org:read"

// DeviceGrant is the RFC 8628 grant type URN.
const DeviceGrant = "urn:ietf:params:oauth:grant-type:device_code"

// Endpoints are the issuer URLs hb uses, read from the discovery document.
type Endpoints struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	RevocationEndpoint    string `json:"revocation_endpoint"`
	DeviceEndpoint        string `json:"device_authorization_endpoint"`
}

// ErrIssuerConnection distinguishes OAuth transport failures from API outages.
var ErrIssuerConnection = errors.New("reaching the sign-in issuer")

// Client talks to one issuer with the CLI's public client ID.
type Client struct {
	clientID string
	http     *http.Client
}

// New builds a client for the issuer. Redirects are disabled: POST bodies may
// contain authorization codes or rotating tokens and must not be forwarded.
func New(clientID string) *Client {
	return &Client{clientID: clientID, http: &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

// endpointURL permits HTTPS, or HTTP to a loopback host for local testing.
func endpointURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("expected an absolute URL without credentials or a fragment")
	}
	host := u.Hostname()
	loopback := host == "localhost" || net.ParseIP(host).IsLoopback()
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback) {
		return nil, errors.New("URL must use HTTPS (HTTP is allowed only on loopback)")
	}
	return u, nil
}

// ValidateIssuer validates the configured URL before sign-in does any work.
func ValidateIssuer(issuer string) error {
	u, err := endpointURL(issuer)
	if err != nil {
		return err
	}
	if u.RawQuery != "" || u.ForceQuery {
		return errors.New("issuer URL must not have a query")
	}
	return nil
}

// Discover fetches the issuer's openid-configuration.
func (c *Client) Discover(ctx context.Context, issuer string) (Endpoints, error) {
	if err := ValidateIssuer(issuer); err != nil {
		return Endpoints{}, fmt.Errorf("not a valid sign-in issuer URL: %w", err)
	}
	u := strings.TrimRight(issuer, "/") + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Endpoints{}, err
	}
	req.Header.Set("User-Agent", "hyperbolic-cli")
	resp, err := c.http.Do(req)
	if err != nil {
		return Endpoints{}, fmt.Errorf("%w: %w", ErrIssuerConnection, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Endpoints{}, fmt.Errorf("sign-in issuer discovery: %s", resp.Status)
	}
	var e Endpoints
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&e); err != nil {
		return Endpoints{}, fmt.Errorf("sign-in issuer discovery: %w", err)
	}
	if e.Issuer != issuer {
		return Endpoints{}, errors.New("sign-in issuer discovery: issuer does not match the configured URL")
	}
	origin, _ := url.Parse(issuer) // already validated above
	for _, endpoint := range []struct{ name, raw string }{
		{"authorization", e.AuthorizationEndpoint}, {"token", e.TokenEndpoint},
		{"device authorization", e.DeviceEndpoint}, {"revocation", e.RevocationEndpoint},
	} {
		if endpoint.raw == "" && (endpoint.name == "device authorization" || endpoint.name == "revocation") {
			continue
		}
		u, err := endpointURL(endpoint.raw)
		if err != nil {
			return Endpoints{}, fmt.Errorf("sign-in issuer discovery: invalid %s endpoint: %w", endpoint.name, err)
		}
		if u.Scheme != origin.Scheme || !strings.EqualFold(u.Host, origin.Host) {
			return Endpoints{}, fmt.Errorf("sign-in issuer discovery: %s endpoint must be on the issuer origin", endpoint.name)
		}
	}
	return e, nil
}

// Tokens is a successful token endpoint response.
type Tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	ExpiresIn    int64  `json:"expires_in"`
	TokenType    string `json:"token_type"`
}

// TokenError is an OAuth error response from the token endpoint.
type TokenError struct {
	Code string `json:"error"`
}

func (e *TokenError) Error() string {
	// Do not print arbitrary issuer response text from credential exchanges.
	switch e.Code {
	case "invalid_request", "invalid_client", "invalid_grant", "invalid_token", "unauthorized_client",
		"unsupported_grant_type", "invalid_scope", "authorization_pending", "slow_down", "access_denied", "expired_token":
		return "sign-in issuer: " + e.Code
	default:
		return "sign-in issuer rejected the OAuth request"
	}
}

// InvalidGrant reports whether the grant is dead (revoked, reused, expired)
// and the user must sign in again.
func InvalidGrant(err error) bool {
	var te *TokenError
	return errors.As(err, &te) && (te.Code == "invalid_grant" || te.Code == "invalid_token")
}

// ExchangeCode trades an authorization code (with the PKCE verifier) for tokens.
func (c *Client) ExchangeCode(ctx context.Context, tokenEndpoint, code, redirectURI, verifier string) (Tokens, error) {
	return c.postToken(ctx, tokenEndpoint, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	})
}

// Refresh trades the refresh token for a new pair. Clerk rotates the refresh
// token on every use; callers must persist the returned pair atomically.
func (c *Client) Refresh(ctx context.Context, tokenEndpoint, refreshToken string) (Tokens, error) {
	return c.postToken(ctx, tokenEndpoint, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	})
}

// DeviceAuth is the RFC 8628 device authorization response.
type DeviceAuth struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int64  `json:"expires_in"`
	Interval                int64  `json:"interval"`
}

// StartDevice asks the issuer for a device code the user approves in a browser.
func (c *Client) StartDevice(ctx context.Context, deviceEndpoint string) (DeviceAuth, error) {
	form := url.Values{"scope": {Scopes}}
	var da DeviceAuth
	if err := c.postForm(ctx, deviceEndpoint, form, &da); err != nil {
		return DeviceAuth{}, err
	}
	if da.DeviceCode == "" || da.UserCode == "" || da.ExpiresIn <= 0 {
		return DeviceAuth{}, errors.New("device authorization: missing code or expiration")
	}
	if _, err := endpointURL(da.VerificationURI); err != nil {
		return DeviceAuth{}, fmt.Errorf("device authorization: invalid verification URL: %w", err)
	}
	if da.VerificationURIComplete != "" {
		if _, err := endpointURL(da.VerificationURIComplete); err != nil {
			return DeviceAuth{}, fmt.Errorf("device authorization: invalid verification URL: %w", err)
		}
	}
	if da.Interval <= 0 {
		da.Interval = 5
	}
	return da, nil
}

// PollDevice makes one device-grant token request. authorization_pending and
// slow_down come back as *TokenError for the caller's poll loop to handle.
func (c *Client) PollDevice(ctx context.Context, tokenEndpoint, deviceCode string) (Tokens, error) {
	return c.postToken(ctx, tokenEndpoint, url.Values{
		"grant_type":  {DeviceGrant},
		"device_code": {deviceCode},
	})
}

// Revoke asks the issuer to revoke a token (best-effort at logout).
func (c *Client) Revoke(ctx context.Context, revocationEndpoint, refreshToken string) error {
	if revocationEndpoint == "" {
		return errors.New("the sign-in issuer has no revocation endpoint")
	}
	form := url.Values{"token": {refreshToken}, "token_type_hint": {"refresh_token"}}
	return c.postForm(ctx, revocationEndpoint, form, nil)
}

func (c *Client) postToken(ctx context.Context, endpoint string, form url.Values) (Tokens, error) {
	var t Tokens
	if err := c.postForm(ctx, endpoint, form, &t); err != nil {
		return Tokens{}, err
	}
	if t.AccessToken == "" {
		return Tokens{}, errors.New("token endpoint returned no access token")
	}
	if t.TokenType != "" && !strings.EqualFold(t.TokenType, "Bearer") {
		return Tokens{}, errors.New("token endpoint did not return a bearer token")
	}
	return t, nil
}

// postForm posts the public client's form and decodes JSON, mapping OAuth
// error bodies to *TokenError.
func (c *Client) postForm(ctx context.Context, endpoint string, form url.Values, out any) error {
	if _, err := endpointURL(endpoint); err != nil {
		return fmt.Errorf("invalid sign-in endpoint: %w", err)
	}
	form.Set("client_id", c.clientID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "hyperbolic-cli")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrIssuerConnection, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var te TokenError
		// Only a client rejection can invalidate a saved refresh grant. Never
		// discard a login on a redirect, a rate limit or an issuer outage.
		if json.Unmarshal(data, &te) == nil && te.Code != "" {
			if !InvalidGrant(&te) || resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized {
				return &te
			}
		}
		return fmt.Errorf("sign-in issuer: %s", resp.Status)
	}
	if out == nil {
		return nil // RFC 7009 explicitly permits an empty successful response.
	}
	return json.Unmarshal(data, out)
}

// PKCE is a fresh verifier and its S256 challenge.
type PKCE struct {
	Verifier  string
	Challenge string
}

// NewPKCE generates a verifier from 32 random bytes (43 base64url chars).
func NewPKCE() (PKCE, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return PKCE{}, err
	}
	v := base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(v))
	return PKCE{Verifier: v, Challenge: base64.RawURLEncoding.EncodeToString(sum[:])}, nil
}

// RandomState returns a URL-safe random string for the OAuth state parameter.
func RandomState() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// Claims are the token claims hb reads for display, expiry and org context.
// They are read WITHOUT signature verification: the tokens came over TLS from
// the issuer's token endpoint, and the API verifies signatures per request.
type Claims struct {
	Subject     string
	Email       string
	ExpiresAt   int64
	OrgID       string
	GrantedOrgs []OrgClaim
}

// OrgClaim mirrors one entry of the granted_orgs claim.
type OrgClaim struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ParseClaims decodes a JWT payload without verifying it.
func ParseClaims(jwt string) (Claims, error) {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return Claims{}, errors.New("token is not a JWT")
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, fmt.Errorf("token claims: %w", err)
	}
	var raw struct {
		Sub         string     `json:"sub"`
		Email       string     `json:"email"`
		Exp         int64      `json:"exp"`
		OrgID       string     `json:"org_id"`
		GrantedOrgs []OrgClaim `json:"granted_orgs"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Claims{}, fmt.Errorf("token claims: %w", err)
	}
	return Claims{
		Subject:     raw.Sub,
		Email:       raw.Email,
		ExpiresAt:   raw.Exp,
		OrgID:       raw.OrgID,
		GrantedOrgs: raw.GrantedOrgs,
	}, nil
}

package login

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"time"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/oidc"
	"github.com/HyperbolicLabs/hb/internal/session"
)

const (
	browserTimeout = 5 * time.Minute
	deviceTimeout  = 15 * time.Minute // Allow Clerk's full ten-minute device code lifetime.
)

type loginCommander struct {
	device       bool
	callbackPort int

	issuer   string
	clientID string

	openBrowser func(string) error
}

func (c *loginCommander) prepare(_ *naja.Command) error {
	if c.callbackPort < 0 || c.callbackPort > 65535 {
		return errors.New("--callback-port must be between 0 and 65535")
	}
	if c.device && c.callbackPort != 0 {
		return errors.New("--callback-port cannot be used with --device")
	}
	issuer, clientID, err := config.OIDC()
	if err != nil {
		return err
	}
	if issuer == "" || clientID == "" {
		return errors.New("sign-in is not configured; set HYPERBOLIC_OIDC_ISSUER and HYPERBOLIC_OIDC_CLIENT_ID, or use `hb account key set`")
	}
	if err := oidc.ValidateIssuer(issuer); err != nil {
		return fmt.Errorf("not a valid sign-in issuer URL: %w", err)
	}
	c.issuer, c.clientID = issuer, clientID
	return nil
}

func (c *loginCommander) run(cmd *naja.Command) error {
	timeout := browserTimeout
	if c.device {
		timeout = deviceTimeout
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
	defer cancel()
	issuerClient := oidc.New(c.clientID)
	endpoints, err := issuerClient.Discover(ctx, c.issuer)
	if err != nil {
		return err
	}
	var tokens oidc.Tokens
	if c.device {
		if endpoints.DeviceEndpoint == "" {
			return errors.New("the sign-in issuer does not support device sign-in")
		}
		tokens, err = deviceFlow(ctx, cmd, issuerClient, endpoints)
	} else {
		tokens, err = c.browserFlow(ctx, cmd, issuerClient, endpoints)
	}
	if err != nil {
		return err
	}
	s, err := session.FromTokens(c.issuer, c.clientID, tokens)
	if err != nil {
		return err
	}
	var previous *config.Session
	if err := config.UpdateSession(ctx, func(old *config.Session) (*config.Session, error) {
		previous = old
		return s, nil
	}); err != nil {
		return err
	}
	// Don't revoke the old grant until its replacement is safely on disk.
	// Never hold the config lock while doing this best-effort cleanup.
	if previous != nil && previous.RefreshToken != s.RefreshToken {
		revokeCtx, stop := context.WithTimeout(ctx, 15*time.Second)
		defer stop()
		if err := session.Revoke(revokeCtx, previous); err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Could not revoke the previous sign-in remotely: %v\n", err)
		}
	}
	return printSummary(cmd, s)
}

// browserFlow runs the loopback redirect flow: PKCE + state, one callback.
func (c *loginCommander) browserFlow(ctx context.Context, cmd *naja.Command, issuerClient *oidc.Client, endpoints oidc.Endpoints) (oidc.Tokens, error) {
	pkce, err := oidc.NewPKCE()
	if err != nil {
		return oidc.Tokens{}, err
	}
	state, err := oidc.RandomState()
	if err != nil {
		return oidc.Tokens{}, err
	}
	loop, err := oidc.StartLoopback(state, c.issuer, c.callbackPort)
	if err != nil {
		return oidc.Tokens{}, err
	}
	defer loop.Close()
	redirectURI := loop.RedirectURI()

	authURL, err := url.Parse(endpoints.AuthorizationEndpoint)
	if err != nil {
		return oidc.Tokens{}, err
	}
	q := authURL.Query()
	q.Set("response_type", "code")
	q.Set("client_id", c.clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", oidc.Scopes)
	q.Set("state", state)
	q.Set("code_challenge", pkce.Challenge)
	q.Set("code_challenge_method", "S256")
	authURL.RawQuery = q.Encode()

	if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Opening the sign-in page. If it does not open, visit:\n\n  %s\n\n", authURL); err != nil {
		return oidc.Tokens{}, err
	}
	open := c.openBrowser
	if open == nil {
		open = openBrowser
	}
	if err := open(authURL.String()); err != nil {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "Could not open a browser automatically; open the URL above manually.")
	}

	code, err := loop.Wait(ctx)
	if err != nil {
		return oidc.Tokens{}, err
	}
	return issuerClient.ExchangeCode(ctx, endpoints.TokenEndpoint, code, redirectURI, pkce.Verifier)
}

// deviceFlow prints the user code and polls until the user approves.
func deviceFlow(ctx context.Context, cmd *naja.Command, issuerClient *oidc.Client, endpoints oidc.Endpoints) (oidc.Tokens, error) {
	da, err := issuerClient.StartDevice(ctx, endpoints.DeviceEndpoint)
	if err != nil {
		return oidc.Tokens{}, err
	}
	message := fmt.Sprintf("On any device, open:\n\n  %s\n\nand enter the code: %s\n", da.VerificationURI, da.UserCode)
	if da.VerificationURIComplete != "" && da.VerificationURIComplete != da.VerificationURI {
		message += fmt.Sprintf("\nOr open this link with the code filled in:\n\n  %s\n", da.VerificationURIComplete)
	}
	if _, err := fmt.Fprintln(cmd.OutOrStdout(), message); err != nil {
		return oidc.Tokens{}, err
	}
	// Cap server-provided durations at the command timeout before converting
	// to time.Duration, avoiding overflow and never polling sooner than asked.
	maxSeconds := int64(deviceTimeout / time.Second)
	codeExpired := errors.New("the sign-in code expired; run `hb login --device` again")
	pollCtx := ctx
	if da.ExpiresIn <= maxSeconds {
		var cancel context.CancelFunc
		pollCtx, cancel = context.WithTimeoutCause(ctx, time.Duration(da.ExpiresIn)*time.Second, codeExpired)
		defer cancel()
	}
	interval := time.Duration(min(da.Interval, maxSeconds)) * time.Second
	for {
		select {
		case <-pollCtx.Done():
			return oidc.Tokens{}, fmt.Errorf("waiting for device sign-in: %w", context.Cause(pollCtx))
		case <-time.After(interval):
		}
		if err := context.Cause(pollCtx); err != nil {
			return oidc.Tokens{}, err
		}
		tokens, err := issuerClient.PollDevice(pollCtx, endpoints.TokenEndpoint, da.DeviceCode)
		var te *oidc.TokenError
		switch {
		case err == nil:
			return tokens, nil
		case errors.As(err, &te) && te.Code == "authorization_pending":
			continue
		case errors.As(err, &te) && te.Code == "slow_down":
			interval += 5 * time.Second
			continue
		case errors.As(err, &te) && te.Code == "access_denied":
			return oidc.Tokens{}, errors.New("sign-in was denied")
		case errors.As(err, &te) && te.Code == "expired_token":
			return oidc.Tokens{}, codeExpired
		default:
			return oidc.Tokens{}, err
		}
	}
}

func printSummary(cmd *naja.Command, s *config.Session) error {
	path, _ := config.Path()
	who := s.Email
	if who == "" {
		who = s.Subject
	}
	msg := "Signed in."
	if who != "" {
		msg = fmt.Sprintf("Signed in as %q.", who)
	}
	if org := activeOrg(s); org != "" {
		msg += fmt.Sprintf("\nOrganization: %q", org)
	}
	msg += fmt.Sprintf("\nAccess token expires %s; hb refreshes it automatically.",
		time.Unix(s.ExpiresAt, 0).UTC().Format(time.RFC3339))
	msg += fmt.Sprintf("\nSaved to %s.", path) + command.ActiveKeyNotice()
	_, err := fmt.Fprintln(cmd.OutOrStdout(), msg)
	return err
}

// activeOrg names the active org from the consented set, falling back to its ID.
func activeOrg(s *config.Session) string {
	if s.OrgID == "" {
		return ""
	}
	for _, o := range s.Orgs {
		if o.ID == s.OrgID && o.Name != "" {
			return fmt.Sprintf("%s (%s)", o.Name, o.ID)
		}
	}
	return s.OrgID
}

// openBrowser opens the URL with the platform's default handler.
func openBrowser(u string) error {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", u)
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		c = exec.Command("xdg-open", u)
	}
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }()
	return nil
}

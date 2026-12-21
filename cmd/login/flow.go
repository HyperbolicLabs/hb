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

	"github.com/HyperbolicLabs/hb/internal/client"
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

	personal, orgs bool
	apiURLFlag     string
	apiURL         string
	scopes         string
	issuer         string
	clientID       string

	openBrowser func(string) error
}

func (c *loginCommander) prepare(cmd *naja.Command) error {
	personal, orgs := c.personal, c.orgs
	c.personal, c.orgs = false, false
	if personal && orgs {
		return errors.New("use either --personal or --orgs, not both")
	}
	apiURL, err := config.ResolveAPIURL(cmd, c.apiURLFlag)
	if err != nil {
		return err
	}
	c.apiURL, err = client.AccountEndpoint(apiURL)
	if err != nil {
		return err
	}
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
	if !personal && !orgs {
		accounts, err := config.LoadAccounts(c.apiURL)
		if err != nil {
			return err
		}
		legacy, err := config.LoadSession()
		if err != nil {
			return err
		}
		if (accounts.Active != "" && accounts.Active != "personal") || (accounts.Active == "" && client.LegacyAt(legacy, c.apiURL)) {
			return errors.New("choose `hb login --personal` or `hb login --orgs` explicitly")
		}
	}
	c.scopes = oidc.PersonalScopes
	if orgs {
		c.scopes = oidc.OrganizationScopes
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
	if c.scopes == oidc.OrganizationScopes && !c.device {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "Approve one organization. If you select several, hb can save only Clerk's default.")
	}
	if c.device {
		if endpoints.DeviceEndpoint == "" {
			return errors.New("the sign-in issuer does not support device sign-in")
		}
		tokens, err = deviceFlow(ctx, cmd, issuerClient, endpoints, c.scopes)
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
	user, account, err := client.InspectGrant(ctx, c.apiURL, s.AccessToken)
	if err != nil {
		return fmt.Errorf("verify sign-in account: %w", err)
	}
	id := account.ID()
	if (id == "personal") != (c.scopes == oidc.PersonalScopes) {
		return fmt.Errorf("sign-in returned %s, which does not match the requested mode; saved accounts were not changed", account.Label())
	}
	s.APIURL, s.UserID, s.Email, s.Account, s.Verified = c.apiURL, user.ID, user.Email, account, true
	var previous []*config.Session
	var active config.Account
	var stillActive string
	if err := config.UpdateAccounts(ctx, c.apiURL, func(a *config.Accounts, legacy **config.Session) (bool, error) {
		if a.UserID != "" && a.UserID != s.UserID {
			return false, errors.New("a different user is signed in to this API; run `hb logout` first")
		}
		for other, g := range a.Grants {
			if other != id && g != nil && g.RefreshToken == s.RefreshToken {
				return false, errors.New("the issuer didn't return an independent grant for this account; saved accounts were not changed")
			}
		}
		previous = append(previous, a.Grants[id])
		if client.LegacyStoredAt(*legacy, c.apiURL) {
			previous = append(previous, *legacy)
			*legacy = nil
		}
		a.Grants[id], a.UserID = s, s.UserID
		if a.Active == "" {
			a.Active = id
		}
		stillActive = a.Active
		if grant := a.Grants[a.Active]; grant != nil {
			active = grant.Account
		}
		return true, nil
	}); err != nil {
		return err
	}
	// Revoke only after the replacement is safely on disk.
	seen := map[string]bool{s.RefreshToken: true}
	for _, old := range previous {
		if old == nil || seen[old.RefreshToken] {
			continue
		}
		seen[old.RefreshToken] = true
		revokeCtx, stop := context.WithTimeout(ctx, 15*time.Second)
		err := session.Revoke(revokeCtx, old)
		stop()
		if err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Could not revoke the previous sign-in remotely: %v\n", err)
		}
	}
	return printSummary(cmd, s, stillActive, active)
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
	q.Set("scope", c.scopes)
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
func deviceFlow(ctx context.Context, cmd *naja.Command, issuerClient *oidc.Client, endpoints oidc.Endpoints, scopes string) (oidc.Tokens, error) {
	da, err := issuerClient.StartDevice(ctx, endpoints.DeviceEndpoint, scopes)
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

func printSummary(cmd *naja.Command, s *config.Session, selected string, active config.Account) error {
	path, _ := config.Path()
	who := s.Email
	if who == "" {
		who = s.Subject
	}
	msg := "Signed in."
	if who != "" {
		msg = fmt.Sprintf("Signed in as %q.", who)
	}
	if selected == s.Account.ID() {
		msg += "\nAccount: " + s.Account.Label()
		if selected == "personal" {
			msg += "\nTo authorize a work account, run `hb login --orgs`."
		}
	} else {
		label := active.Label()
		if active.ID() == "" {
			label = fmt.Sprintf("%q (unavailable)", selected)
		}
		msg += fmt.Sprintf("\nAuthorized: %s.\nStill selected: %s. Run `hb account context use %s` to switch.", s.Account.Label(), label, s.Account.ID())
	}
	msg += fmt.Sprintf("\nAccess token expires %s; hb refreshes it automatically.",
		time.Unix(s.ExpiresAt, 0).UTC().Format(time.RFC3339))
	msg += fmt.Sprintf("\nSaved to %s.", path) + command.ActiveKeyNotice()
	_, err := fmt.Fprintln(cmd.OutOrStdout(), msg)
	return err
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

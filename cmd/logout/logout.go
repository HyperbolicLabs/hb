// Package logout removes the saved Clerk sign-in and revokes its refresh token.
package logout

import (
	"context"
	"fmt"
	"time"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/session"
)

const logoutShortDesc = "Remove saved sign-ins and revoke their refresh tokens"

const logoutLongDesc = `Sign out of all saved accounts for the configured API endpoint.

hb removes the grants from the config and asks the issuer to revoke their
refresh tokens. A network failure does not prevent local sign-out.
A saved API key is not touched.`

type logoutCommander struct{ apiURLFlag, apiURL string }

// NewLogoutCmd creates the logout command.
func NewLogoutCmd() *naja.Command { return newLogoutCmd(&logoutCommander{}) }

func newLogoutCmd(c *logoutCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "logout", Short: logoutShortDesc, Long: logoutLongDesc, Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error { return c.prepare(cmd) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	config.AddAPIURLFlag(cmd, &c.apiURLFlag)
	return cmd
}

func (c *logoutCommander) prepare(cmd *naja.Command) error {
	apiURL, err := config.ResolveAPIURL(cmd, c.apiURLFlag)
	if err != nil {
		return err
	}
	c.apiURL, err = client.AccountEndpoint(apiURL)
	return err
}

func (c *logoutCommander) run(cmd *naja.Command) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
	defer cancel()
	var grants []*config.Session
	var removed bool
	if err := config.UpdateAccounts(ctx, c.apiURL, func(a *config.Accounts, legacy **config.Session) (bool, error) {
		for _, g := range a.Grants {
			if g != nil {
				grants = append(grants, g)
			}
		}
		if client.LegacyStoredAt(*legacy, c.apiURL) {
			grants = append(grants, *legacy)
			*legacy = nil
		}
		removed = len(grants) != 0 || a.Active != ""
		*a = config.Accounts{}
		return removed, nil
	}); err != nil {
		return err
	}
	if !removed {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No saved sign-in to remove."+command.ActiveKeyNotice())
		return err
	}
	seen := make(map[string]bool)
	for _, g := range grants {
		if g.RefreshToken == "" || seen[g.RefreshToken] {
			continue
		}
		seen[g.RefreshToken] = true
		if err := session.Revoke(ctx, g); err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Could not revoke a refresh token remotely: %v\n", err)
		}
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), "Signed out; removed saved sign-ins for this API."+command.ActiveKeyNotice())
	return err
}

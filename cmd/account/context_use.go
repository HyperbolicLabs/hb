package account

import (
	"errors"
	"fmt"
	"strings"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/session"
)

const contextUseShortDesc = "Select a saved account for future commands"
const contextUseLongDesc = `Select Personal or an authorized organization by slug or ID.

This changes the local default only. Use --context on an API command for a one-command override.`

type contextUseCommander struct {
	contextEndpoint
	selector string
}

func newContextUseCmd() *naja.Command { return newContextUseCommander(&contextUseCommander{}) }

func newContextUseCommander(c *contextUseCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "use <personal|org-slug|org-id>", Short: contextUseShortDesc, Long: contextUseLongDesc, Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error {
			if err := c.prepare(cmd); err != nil {
				return err
			}
			c.selector = strings.TrimSpace(args[0])
			if c.selector == "" {
				return errors.New("account selector must not be empty")
			}
			return keyOverride()
		},
		RunE: func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.addFlags(cmd)
	return cmd
}

func (c *contextUseCommander) run(cmd *naja.Command) error {
	a, err := config.LoadAccounts(c.url)
	if err != nil {
		return err
	}
	var legacy *config.Session
	if len(a.Grants) == 0 && a.Active == "" {
		legacy, err = inspectLegacy(cmd, c.url)
		if err != nil {
			return command.APIError("verify previous sign-in", err)
		}
		if legacy != nil {
			a.Grants = map[string]*config.Session{legacy.Account.ID(): legacy}
		}
	}
	id, err := a.Select(c.selector)
	if err != nil {
		return err
	}
	grant := a.Grants[id]
	if grant == nil {
		return unavailableContext(id)
	}
	account := grant.Account
	if legacy == nil {
		account, err = client.CheckGrant(cmd.Context(), c.url, id, grant.LoginID)
		if err != nil {
			return command.APIError("verify selected account", err)
		}
	}
	err = config.UpdateAccounts(cmd.Context(), c.url, func(current *config.Accounts, old **config.Session) (bool, error) {
		if err := keyOverride(); err != nil {
			return false, err
		}
		if legacy != nil {
			if current.Active != "" || len(current.Grants) != 0 || *old == nil || (*old).LoginID != legacy.LoginID || (*old).AccessToken != legacy.AccessToken {
				return false, session.ErrLoginChanged
			}
			current.Grants[id], current.UserID, *old = legacy, legacy.UserID, nil
		} else if g := current.Grants[id]; g == nil || g.LoginID != grant.LoginID || !g.Verified {
			return false, session.ErrLoginChanged
		}
		changed := legacy != nil || current.Active != id
		current.Active = id
		return changed, nil
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Now using %s.\n", account.Label())
	return err
}

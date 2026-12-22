package account

import (
	"errors"
	"fmt"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/session"
)

const contextShortDesc = "Show or select the account hb uses"
const contextLongDesc = `Show the effective account, list authorized accounts, or switch between them.

Personal and work accounts are selected independently of your dashboard session.
Use hb login --personal or hb login --orgs to authorize another account.`

type contextEndpoint struct{ flag, url string }

func (e *contextEndpoint) addFlags(cmd *naja.Command) { config.AddAPIURLFlag(cmd, &e.flag) }

func (e *contextEndpoint) prepare(cmd *naja.Command) error {
	apiURL, err := config.ResolveAPIURL(cmd, e.flag)
	if err != nil {
		return err
	}
	e.url, err = client.AccountEndpoint(apiURL)
	return err
}

func newContextCmd() *naja.Command { return newContextCommander(&contextEndpoint{}) }

func newContextCommander(e *contextEndpoint) *naja.Command {
	cmd := &naja.Command{
		Use: "context", Short: contextShortDesc, Long: contextLongDesc, Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error { return e.prepare(cmd) },
		RunE: func(cmd *naja.Command, _ []string) error {
			r, err := client.Resolve(e.url, client.AuthRequired)
			if err != nil {
				return err
			}
			if err := r.Ready(cmd.Context()); err != nil {
				return err
			}
			_, account, _, err := client.CurrentAccount(cmd.Context(), r.Client)
			if err != nil {
				return command.APIError("get current account", err)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Account: %s\n", account.Label())
			return err
		},
	}
	e.addFlags(cmd)
	cmd.AddCommand(newContextListCmd(), newContextUseCmd())
	return cmd
}

// Read a pre-context sign-in only at its original endpoint, and only from the
// credential itself. Local token hints are not a migration source.
func inspectLegacy(cmd *naja.Command, apiURL string) (*config.Session, error) {
	g, err := config.LoadSession()
	if err != nil || !client.LegacyAt(g, apiURL) {
		return nil, err
	}
	token, err := session.Token(cmd.Context(), g.LoginID)
	if err != nil {
		return nil, err
	}
	user, account, err := client.InspectGrant(cmd.Context(), apiURL, token)
	if err != nil {
		return nil, err
	}
	current, err := config.LoadSession()
	if err != nil {
		return nil, err
	}
	if current == nil || current.LoginID != g.LoginID || current.AccessToken != token {
		return nil, session.ErrLoginChanged
	}
	current.APIURL, current.UserID, current.Email, current.Account, current.Verified = apiURL, user.ID, user.Email, account, true
	return current, nil
}

func keyOverride() error {
	key, source, err := config.APIKey()
	if err != nil {
		return err
	}
	if key != "" {
		return client.ActiveKeyError(source)
	}
	return nil
}

func unavailableContext(id string) error {
	if id == "personal" {
		return errors.New("personal account is unavailable; run `hb login --personal`")
	}
	return fmt.Errorf("organization %q is unavailable; run `hb login --orgs`", id)
}

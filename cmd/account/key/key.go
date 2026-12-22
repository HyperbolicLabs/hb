// Package key holds the commands that save, show and remove the API key hb uses.
package key

import (
	"fmt"
	"time"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/config"
)

const keyShortDesc = "Show the active credential or manage a saved API key"

const keyLongDesc = `Show which credential hb uses. API keys are masked.

The key is saved to ~/.config/hyperbolic/config.json (or under
XDG_CONFIG_HOME), readable only by you. HYPERBOLIC_API_KEY, when set, is
used instead of the saved key.`

// NewKeyCmd creates the key command. Run bare, it shows the active credential.
func NewKeyCmd() *naja.Command {
	cmd := &naja.Command{
		Use:   "key",
		Short: keyShortDesc,
		Long:  keyLongDesc,
		Example: `  hb account key           # show the active credential without revealing it
  hb account key set       # verify and save a key from a hidden prompt or pipe
  hb account key remove    # forget the saved key without revoking it`,
		Args: naja.NoArgs,
		RunE: showKey,
	}
	cmd.AddCommand(newSetCmd(), newRemoveCmd())
	return cmd
}

func showKey(cmd *naja.Command, _ []string) error {
	key, source, err := config.APIKey()
	if err != nil {
		return err
	}
	msg := "No API key is set. Run hb login to sign in, or hb account key set to save a key."
	switch source {
	case config.SourceEnv:
		msg = fmt.Sprintf("Using the API key ending %s from HYPERBOLIC_API_KEY.", mask(key))
	case config.SourceFile:
		path, _ := config.Path()
		msg = fmt.Sprintf("Using the API key ending %s saved in %s.", mask(key), path)
	case config.SourceNone:
		apiURL, err := config.APIURL(nil)
		if err != nil {
			return err
		}
		apiURL, err = client.AccountEndpoint(apiURL)
		if err != nil {
			return err
		}
		a, err := config.LoadAccounts(apiURL)
		if err != nil {
			return err
		}
		s := a.Grants[a.Active]
		if a.Active == "" {
			legacy, err := config.LoadSession()
			if err != nil {
				return err
			}
			if client.LegacyAt(legacy, apiURL) {
				s = legacy
			}
		} else if s == nil {
			msg = fmt.Sprintf("The selected account %q needs authorization. Run hb login --personal or hb login --orgs.", a.Active)
		}
		if s != nil {
			msg = "Using a saved sign-in."
			who := s.Email
			if who == "" {
				who = s.Subject
			}
			if who != "" {
				msg = fmt.Sprintf("Using the saved sign-in for %q.", who)
			}
			if s.Account.ID() != "" {
				msg += " Account: " + s.Account.Label() + "."
			}
			if s.ExpiresAt > 0 {
				msg += fmt.Sprintf(" Access token expiry: %s.", time.Unix(s.ExpiresAt, 0).UTC().Format(time.RFC3339))
			}
		}
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), msg)
	return err
}

func mask(key string) string {
	const visible = 4
	return "..." + key[max(0, len(key)-visible):]
}

func envKeySet() bool {
	_, source, _ := config.APIKey()
	return source == config.SourceEnv
}

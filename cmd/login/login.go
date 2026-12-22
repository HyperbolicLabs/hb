// Package login signs the user in to Hyperbolic through Clerk and saves the
// short-lived tokens, replacing the need to paste a static API key.
package login

import (
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/config"
)

const loginShortDesc = "Sign in to Hyperbolic in a browser and save a short-lived token"

const loginLongDesc = `Sign in to Hyperbolic through the browser and save short-lived tokens.

On a fresh sign-in, hb uses your Personal account. Use --orgs to authorize a
work account; approve one organization per sign-in. Add another account without
changing the active one. Use hb account context use to switch saved accounts.
Tokens live beside the API key in
~/.config/hyperbolic/config.json (or under XDG_CONFIG_HOME).

On a machine without a browser, use --device: hb prints a code and a URL to
open on another device. Set --callback-port if your browser redirect is
registered with a fixed port instead of a dynamically assigned port.

Sign-in defaults to Hyperbolic's production Clerk OAuth application. Set
HYPERBOLIC_OIDC_ISSUER and HYPERBOLIC_OIDC_CLIENT_ID to use another application.
A saved API key or HYPERBOLIC_API_KEY takes priority over the sign-in. Use API
keys for unattended CI.`

// NewLoginCmd creates the login command.
func NewLoginCmd() *naja.Command {
	return newLoginCmd(&loginCommander{})
}

func newLoginCmd(cmder *loginCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "login",
		Short: loginShortDesc,
		Long:  loginLongDesc,
		Example: `  hb login                 # sign in to Personal on this machine
  hb login --orgs          # authorize a work organization
  hb login --device --orgs # authorize an organization from a headless terminal`,
		Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	config.AddAPIURLFlag(cmd, &cmder.apiURLFlag)
	cmd.Flags().NewVar(&cmder.personal, "personal", false, "authorize your Personal account without organization access")
	cmd.Flags().NewVar(&cmder.orgs, "orgs", false, "authorize a work organization")
	cmd.Flags().NewVar(&cmder.device, "device", false, "sign in with a code on another device (no local browser needed)")
	cmd.Flags().NewVar(&cmder.callbackPort, "callback-port", 0, "local browser callback port (0 lets the OS choose)")
	return cmd
}

// Package login signs the user in to Hyperbolic through Clerk and saves the
// short-lived tokens, replacing the need to paste a static API key.
package login

import (
	"github.com/naja-go/naja"
)

const loginShortDesc = "Sign in to Hyperbolic in a browser and save a short-lived token"

const loginLongDesc = `Sign in to Hyperbolic through the browser and save short-lived tokens.

hb opens the sign-in page. After you approve access, hb saves an access token
and a refresh token. Tokens live beside the API key in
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
		Example: `  hb login           # sign in via the browser on this machine
  hb login --device  # sign in from another device with a short code`,
		Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmd.Flags().NewVar(&cmder.device, "device", false, "sign in with a code on another device (no local browser needed)")
	cmd.Flags().NewVar(&cmder.callbackPort, "callback-port", 0, "local browser callback port (0 lets the OS choose)")
	return cmd
}

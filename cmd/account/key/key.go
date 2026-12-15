// Package key holds the commands that save, show and remove the API key hb uses.
package key

import (
	"fmt"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/config"
)

const keyShortDesc = "Show, save or remove the API key hb uses"

const keyLongDesc = `Show which API key hb uses, masked, and where it comes from.

The key is saved to ~/.config/hyperbolic/config.json (or under
XDG_CONFIG_HOME), readable only by you. HYPERBOLIC_API_KEY, when set, is
used instead of the saved key.`

// NewKeyCmd creates the key command. Run bare, it shows which key is in use.
func NewKeyCmd() *naja.Command {
	cmd := &naja.Command{
		Use:   "key",
		Short: keyShortDesc,
		Long:  keyLongDesc,
		Example: `  hb account key           # show the source and last 4 characters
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
	msg := "No API key is set. Run hb account key set to save one."
	switch source {
	case config.SourceEnv:
		msg = fmt.Sprintf("Using the API key ending %s from HYPERBOLIC_API_KEY.", mask(key))
	case config.SourceFile:
		path, _ := config.Path()
		msg = fmt.Sprintf("Using the API key ending %s saved in %s.", mask(key), path)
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

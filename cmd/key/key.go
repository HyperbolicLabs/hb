// Package key holds the commands that save, show and remove the API key hb uses.
package key

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/huh/v2"
	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

// NewKeyCmd creates the key command. Run bare, it shows which key is in use.
func NewKeyCmd() *naja.Command {
	cmd := &naja.Command{
		Use:   "key",
		Short: "Show, save or remove the API key hb uses",
		Long: `Show which API key hb uses, masked, and where it comes from.

The key is saved to ~/.config/hyperbolic/config.json (or under
XDG_CONFIG_HOME), readable only by you. HYPERBOLIC_API_KEY, when set, is
used instead of the saved key.`,
		Example: `  hb key           # show which key is in use (last 4 characters only)
  hb key set       # paste your key at the hidden prompt; it is checked, then saved
  hb key remove    # delete the saved key`,
		Args: naja.NoArgs,
		RunE: showKey,
	}
	cmd.AddCommand(newSetCmd(), newRemoveCmd())
	return cmd
}

func newSetCmd() *naja.Command {
	var (
		apiURL    string
		skipCheck bool
	)
	cmd := &naja.Command{
		Use:   "set",
		Short: "Ask for an API key, check it, and save it for later runs",
		Long: `Ask for an API key, check it, and save it for later runs.

The key is never taken as an argument, so it stays out of shell history.
It is also read from a pipe.`,
		Example: `  hb key set
  pbpaste | hb key set`,
		Args: naja.NoArgs,
		RunE: func(cmd *naja.Command, _ []string) error {
			resolved, err := config.ResolveAPIURL(cmd, apiURL)
			if err != nil {
				return err
			}
			if err := client.ValidateBaseURL(resolved); err != nil {
				return fmt.Errorf("not a valid API URL: %w", err)
			}
			key, err := readKey(cmd.InOrStdin())
			if err != nil {
				return err
			}
			if key == "" {
				return errors.New("no API key was entered")
			}

			if !skipCheck {
				sdk, err := client.New(resolved, key)
				if err != nil {
					return err
				}
				if err := verify(cmd, sdk); err != nil {
					return err
				}
			}
			if err := config.SaveKey(key); err != nil {
				return err
			}

			path, _ := config.Path()
			msg := fmt.Sprintf("Saved the API key ending %s to %s.", mask(key), path)
			if envKeySet() {
				msg += "\nHYPERBOLIC_API_KEY is set in this shell and takes priority over the saved key."
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), msg)
			return err
		},
	}
	config.AddAPIURLFlag(cmd, &apiURL)
	cmd.Flags().NewVar(&skipCheck, "skip-check", false, "save the key without checking it against the API")
	return cmd
}

func showKey(cmd *naja.Command, _ []string) error {
	key, source, err := config.APIKey()
	if err != nil {
		return err
	}
	msg := "No API key is set. Run hb key set to save one."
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

func newRemoveCmd() *naja.Command {
	return &naja.Command{
		Use:   "remove",
		Short: "Remove the saved key",
		Args:  naja.NoArgs,
		RunE: func(cmd *naja.Command, _ []string) error {
			removed, err := config.RemoveKey()
			if err != nil {
				return err
			}
			msg := "No saved API key to remove."
			if removed {
				path, _ := config.Path()
				msg = fmt.Sprintf("Removed the saved API key from %s.", path)
			}
			if envKeySet() {
				msg += "\nHYPERBOLIC_API_KEY is still set in this shell, so hb keeps using that key."
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), msg)
			return err
		},
	}
}

// readKey prompts for the key without echoing it on a terminal, and reads a
// pipe whole, so `pbpaste | hb key set` works.
func readKey(in io.Reader) (string, error) {
	if !ui.IsTerminal(in) {
		data, err := io.ReadAll(in)
		return strings.TrimSpace(string(data)), err
	}
	var key string
	err := huh.NewInput().
		Title("Hyperbolic API key").
		EchoMode(huh.EchoModePassword).
		Value(&key).
		Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return "", errors.New("cancelled")
	}
	return strings.TrimSpace(key), err
}

func verify(cmd *naja.Command, client *hyperbolic.Client) error {
	_, err := client.Users.Me(cmd.Context())
	switch {
	case hyperbolic.IsUnauthorized(err):
		return fmt.Errorf("API rejected that API key (HTTP %d), so it was not saved: %w", hyperbolic.StatusCode(err), err)
	case err != nil:
		return fmt.Errorf("could not check the key, so it was not saved: %w", err)
	}
	return nil
}

func mask(key string) string {
	const visible = 4
	return "..." + key[max(0, len(key)-visible):]
}

func envKeySet() bool {
	return strings.TrimSpace(os.Getenv(config.EnvAPIKey)) != ""
}

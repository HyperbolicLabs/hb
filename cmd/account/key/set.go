package key

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"charm.land/huh/v2"
	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const setShortDesc = "Ask for an API key, check it, and save it for later runs"

const setLongDesc = `Ask for an API key, check it, and save it for later runs.

The key is never taken as an argument, so it stays out of shell history.
It is also read from a pipe.`

type setCommander struct {
	apiURL    string
	skipCheck bool
}

func newSetCmd() *naja.Command {
	cmder := &setCommander{}
	cmd := &naja.Command{
		Use:   "set",
		Short: setShortDesc,
		Long:  setLongDesc,
		Example: `  hb account key set
  pbpaste | hb account key set`,
		Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	config.AddAPIURLFlag(cmd, &cmder.apiURL)
	cmd.Flags().NewVar(&cmder.skipCheck, "skip-check", false, "save the key without checking it against the API")
	return cmd
}

func (c *setCommander) prepare(cmd *naja.Command) error {
	resolved, err := config.ResolveAPIURL(cmd, c.apiURL)
	if err != nil {
		return err
	}
	if err := client.ValidateBaseURL(resolved); err != nil {
		return fmt.Errorf("not a valid API URL: %w", err)
	}
	c.apiURL = resolved
	return nil
}

func (c *setCommander) run(cmd *naja.Command) error {
	key, err := readKey(cmd.InOrStdin())
	if err != nil {
		return err
	}
	if key == "" {
		return errors.New("no API key was entered")
	}
	if !c.skipCheck {
		sdk, err := client.New(c.apiURL, key)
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
}

// readKey prompts without echoing on a terminal, or reads a pipe whole.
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

// Package command shares API and terminal behavior across command groups.
package command

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

// API holds the shared flags and resolved client for one command execution.
type API struct {
	baseURL string
	output  string

	URL    string
	Client *hyperbolic.Client
}

// AddFlags registers --api-url and --output.
func (a *API) AddFlags(cmd *naja.Command) {
	a.AddConnectionFlag(cmd)
	cmd.Flags().NewVar(&a.output, "output", "text", "output format (text or json)")
}

// AddConnectionFlag registers only --api-url, for commands that do not render output.
func (a *API) AddConnectionFlag(cmd *naja.Command) {
	a.output = "text"
	config.AddAPIURLFlag(cmd, &a.baseURL)
}

// Prepare validates output and the endpoint before loading credentials.
func (a *API) Prepare(cmd *naja.Command) error {
	a.URL, a.Client = "", nil
	if a.output != "text" && a.output != "json" {
		return fmt.Errorf("unknown output format %q; use text or json", a.output)
	}
	baseURL, err := config.ResolveAPIURL(cmd, a.baseURL)
	if err != nil {
		return err
	}
	if err := client.ValidateBaseURL(baseURL); err != nil {
		return fmt.Errorf("not a valid API URL: %w", err)
	}
	key, _, err := config.APIKey()
	if err != nil {
		return err
	}
	if key == "" {
		return errors.New("no API key; run `hb key set` or set HYPERBOLIC_API_KEY")
	}
	a.Client, err = client.New(baseURL, key)
	if err != nil {
		return err
	}
	a.URL = baseURL
	return nil
}

// JSON reports whether the user selected machine-readable output.
func (a *API) JSON() bool { return a.output == "json" }

// WriteJSON writes one JSON value on stdout.
func WriteJSON(cmd *naja.Command, result any) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}

// APIError adds a command-specific hint without losing the SDK error chain.
func APIError(action string, err error) error {
	if hyperbolic.IsUnauthorized(err) {
		return fmt.Errorf("%s: API rejected the key (HTTP %d); run `hb key` to see which key is in use: %w", action, hyperbolic.StatusCode(err), err)
	}
	return fmt.Errorf("%s: %w", action, err)
}

// MutationError tells a user how to check an ambiguous write instead of retrying.
func MutationError(action string, err error, reconcile string) error {
	if hyperbolic.IsOutcomeUnknown(err) {
		return fmt.Errorf("%s may have taken effect; %s before trying again: %w", action, reconcile, err)
	}
	return APIError(action, err)
}

// AddYesFlag registers the explicit acknowledgement for a guarded write.
func AddYesFlag(cmd *naja.Command, yes *bool) {
	cmd.Flags().NewVar(yes, "yes", false, "confirm without prompting")
}

// CheckConfirmation rejects noninteractive writes before a command does work.
func CheckConfirmation(cmd *naja.Command, json, yes bool) error {
	if !yes && (json || !ui.IsTerminal(cmd.InOrStdin()) || !ui.IsTerminal(cmd.ErrOrStderr())) {
		return errors.New("confirmation required; pass --yes to continue without an interactive prompt")
	}
	return nil
}

// Confirm describes the operation on stderr and reads a yes/no answer from a terminal.
func Confirm(cmd *naja.Command, json, yes bool, detail string) error {
	if err := CheckConfirmation(cmd, json, yes); err != nil {
		return err
	}
	if yes {
		return nil
	}
	if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "%s\nContinue? [y/N] ", detail); err != nil {
		return err
	}
	answer, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil {
		return fmt.Errorf("read confirmation: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	default:
		return errors.New("cancelled")
	}
}

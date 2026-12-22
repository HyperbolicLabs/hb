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
	Output
	baseURL string

	URL    string
	Client *hyperbolic.Client
}

// AddFlags registers the endpoint, account selector, and output flags.
func (a *API) AddFlags(cmd *naja.Command) {
	config.AddAPIURLFlag(cmd, &a.baseURL)
	config.AddContextFlag(cmd)
	a.Output.AddFlags(cmd)
}

// Output controls the format of a data command's result.
type Output struct {
	jsonFlag   bool
	outputFlag string
	json       bool
}

// AddFlags registers --json and the hidden --output spelling.
func (a *Output) AddFlags(cmd *naja.Command) {
	cmd.Flags().NewVar(&a.jsonFlag, "json", false, "print the result as JSON")
	cmd.Flags().NewVar(&a.outputFlag, "output", "text", "output format (text or json)").Hidden = true
}

// Prepare validates output and the endpoint before loading credentials.
func (a *API) Prepare(cmd *naja.Command) error {
	return a.prepare(cmd, false)
}

// PrepareGuarded rejects noninteractive writes before redeeming a refresh token.
func (a *API) PrepareGuarded(cmd *naja.Command, yes bool) error {
	return a.prepare(cmd, !yes)
}

func (a *API) prepare(cmd *naja.Command, needsPrompt bool) error {
	a.URL, a.Client = "", nil
	selector, err := config.ContextFlag(cmd)
	if err != nil {
		return err
	}
	if err := a.Output.Prepare(cmd); err != nil {
		return err
	}
	baseURL, err := config.ResolveAPIURL(cmd, a.baseURL)
	if err != nil {
		return err
	}
	resolved, err := client.ResolveContext(baseURL, client.AuthRequired, selector)
	if err != nil {
		return err
	}
	if needsPrompt {
		if err := CheckConfirmation(cmd, a.JSON(), false); err != nil {
			return err
		}
	}
	if err := resolved.Ready(cmd.Context()); err != nil {
		return err
	}
	a.Client = resolved.Client
	a.URL = baseURL
	return nil
}

// Prepare resolves the output requested for this invocation.
func (a *Output) Prepare(cmd *naja.Command) error {
	a.json = false
	jsonFlag, outputFlag := cmd.Flags().Lookup("json"), cmd.Flags().Lookup("output")
	jsonSet, outputSet := jsonFlag.Changed, outputFlag.Changed
	json, output := a.jsonFlag, a.outputFlag
	// Naja keeps the parsed values between executions.
	a.jsonFlag, a.outputFlag = false, "text"
	jsonFlag.Changed, outputFlag.Changed = false, false

	if output != "text" && output != "json" {
		return fmt.Errorf("unknown output format %q; use text or json", output)
	}
	if jsonSet && outputSet && json != (output == "json") {
		return errors.New("--json and --output select different output formats")
	}
	a.json = json || output == "json"
	return nil
}

// JSON reports whether the user selected machine-readable output.
func (a *Output) JSON() bool { return a.json }

// WriteJSON writes one JSON value on stdout.
func WriteJSON(cmd *naja.Command, result any) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}

// ActiveKeyNotice explains why signing in or out did not change the active credential.
func ActiveKeyNotice() string {
	_, source, err := config.APIKey()
	if err != nil {
		return "\nCould not check the active credential; run `hb account key`."
	}
	switch source {
	case config.SourceEnv:
		return "\nHYPERBOLIC_API_KEY is still active and takes priority over any saved sign-in."
	case config.SourceFile:
		return "\nYour saved API key is still active and takes priority over any saved sign-in. Use `hb account key remove` to forget it."
	default:
		return ""
	}
}

// APIError adds a command-specific hint without losing the SDK error chain.
func APIError(action string, err error) error {
	err = client.RequestError(err)
	if hyperbolic.IsUnauthorized(err) {
		return fmt.Errorf("%s: API rejected the credential (HTTP %d); run `hb account key` to see which credential is in use: %w", action, hyperbolic.StatusCode(err), err)
	}
	return fmt.Errorf("%s: %w", action, err)
}

// MutationError tells a user how to check an ambiguous write instead of retrying.
func MutationError(action string, err error, reconcile string) error {
	err = client.RequestError(err)
	if hyperbolic.IsOutcomeUnknown(err) {
		return fmt.Errorf("%s may have taken effect; %s before trying again: %w", action, reconcile, err)
	}
	return APIError(action, err)
}

// AddYesFlag registers the explicit acknowledgement for a guarded write.
func AddYesFlag(cmd *naja.Command, yes *bool) {
	cmd.Flags().NewVar(yes, "yes", false, "confirm without prompting")
	// Parsing can fail after --yes was set, before prepare can consume it.
	cmd.SetFlagErrorFunc(func(_ *naja.Command, err error) error {
		*yes = false
		return err
	})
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

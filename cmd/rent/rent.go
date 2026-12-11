// Package rent implements the GPU rental workflow.
package rent

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd/gpus"
)

const rentShort = "Find, rent and manage GPU capacity"
const rentLong = `Find, rent and manage GPU capacity. Use options to find on-demand capacity
or watch to check for spot capacity without buying anything.`

// NewRentCmd creates the GPU rental command group.
func NewRentCmd() *naja.Command {
	cmd := &naja.Command{Use: "rent", Short: rentShort, Long: rentLong, Args: naja.NoArgs, RunE: showHelp}
	cmd.AddCommand(
		gpus.NewRentOptionsCmd(), gpus.NewRentWatchCmd(), NewListCmd(), NewShowCmd(),
		NewHistoryCmd(), NewSummaryCmd(), NewCreateCmd(), NewWaitCmd(), NewSSHCmd(),
		NewTerminateCmd(), NewUpdateCmd(), NewRebootCmd(), NewMonitoringCmd(), NewReservationCmd(),
	)
	return cmd
}

func showHelp(cmd *naja.Command, _ []string) error { return cmd.Help() }

func validateTarget(value, name string) error {
	if value == "" || strings.TrimSpace(value) != value || strings.ContainsFunc(value, unicode.IsControl) {
		return fmt.Errorf("%s must be nonempty, without surrounding whitespace or control characters", name)
	}
	return nil
}

func validateLabel(label string, allowEmpty bool) error {
	if label == "" && allowEmpty {
		return nil
	}
	if strings.TrimSpace(label) == "" || strings.ContainsFunc(label, unicode.IsControl) {
		return errors.New("--label must not be blank or contain control characters")
	}
	return nil
}

// terminalText prevents API text from injecting terminal controls or line breaks.
func terminalText(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '\uFFFD'
		}
		return r
	}, value)
}

func showReconciliation(id string) string {
	return fmt.Sprintf("check `hb rent show %s`", shellWord(id))
}

func checkAcknowledgement(wantID, gotID string) error {
	if wantID != gotID {
		return fmt.Errorf("API did not acknowledge rental %q (returned ID %q): %w", wantID, gotID, hyperbolic.ErrOutcomeUnknown)
	}
	return nil
}

// Package volume manages Hyperbolic network storage volumes.
package volume

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const volumeShortDesc = "Manage network storage volumes"
const volumeLongDesc = `Manage network storage volumes independently of GPU rentals.

Use options to see available regions, capacity limits and prices, and list
to see volumes you own. Volumes can be attached to eligible bare-metal rentals.
Ending a rental does not delete its volumes.`

// NewVolumeCmd creates the volume command group. Run bare, it prints help.
func NewVolumeCmd() *naja.Command {
	cmd := &naja.Command{
		Use:   "volume",
		Short: volumeShortDesc,
		Long:  volumeLongDesc,
		Example: `  hb volume options
  hb volume list --json`,
		Args: naja.NoArgs,
		RunE: func(cmd *naja.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(NewOptionsCmd(), NewListCmd(), NewCreateCmd(), NewUpdateCmd(), NewAttachCmd(), NewDeleteCmd())
	return cmd
}

const (
	minSizeGB = 256
	maxSizeGB = 64000
)

var validLabel = regexp.MustCompile(`^[a-zA-Z0-9_-]{4,255}$`)

func validateLabel(label string) error {
	if !validLabel.MatchString(label) {
		return fmt.Errorf("--label must have 4–255 characters: letters, digits, '_' or '-'")
	}
	return nil
}

func validateSize(sizeGB int) error {
	if sizeGB < minSizeGB || sizeGB > maxSizeGB {
		return fmt.Errorf("--size-gb must be between %d and %d GB", minSizeGB, maxSizeGB)
	}
	return nil
}

func volumeID(cmd *naja.Command) (string, error) {
	id := strings.TrimSpace(cmd.Flags().Args()[0])
	if id == "" {
		return "", fmt.Errorf("VOLUME_ID must not be empty")
	}
	return id, nil
}

func writeAcknowledgement(cmd *naja.Command, api *command.API, detail string, result any, responseID, message string) error {
	if api.JSON() {
		// The SDK returns a zero-valued model for an empty acceptance body.
		if responseID == "" && message == "" {
			return command.WriteJSON(cmd, nil)
		}
		return command.WriteJSON(cmd, result)
	}
	if message != "" {
		detail += " API: " + message
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), detail+" Check `hb volume list` for the current state.")
	return err
}

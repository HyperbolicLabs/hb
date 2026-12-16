package volume

import (
	"fmt"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const attachShortDesc = "Request attachment of a volume to a bare-metal machine"
const attachLongDesc = `Request attachment of a network storage volume to a bare-metal machine.

Use --machine to name an eligible bare-metal machine by ID. The API checks eligibility.`

type attachCommander struct {
	api       command.API
	machineID string
	params    hyperbolic.AttachStorageVolumeParams
}

// NewAttachCmd creates the volume attach command.
func NewAttachCmd() *naja.Command { return newAttachCmd(&attachCommander{}) }

func newAttachCmd(cmder *attachCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "attach VOLUME_ID --machine MACHINE_ID",
		Short:   attachShortDesc,
		Long:    attachLongDesc,
		Example: "  hb volume attach vol_123 --machine rnt_123",
		Args:    naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.api.AddFlags(cmd)
	cmd.Flags().NewVar(&cmder.machineID, "machine", "", "bare-metal machine ID (required)")
	return cmd
}

func (c *attachCommander) prepare(cmd *naja.Command) error {
	id, err := volumeID(cmd)
	if err != nil {
		return err
	}
	machineID := strings.TrimSpace(c.machineID)
	if machineID == "" {
		return fmt.Errorf("--machine requires a bare-metal machine ID")
	}
	c.params = hyperbolic.AttachStorageVolumeParams{StorageVolumeID: id, RentalIds: []string{machineID}}
	return c.api.Prepare(cmd)
}

func (c *attachCommander) run(cmd *naja.Command) error {
	result, err := c.api.Client.StorageVolumes.Attach(cmd.Context(), c.params)
	if err != nil {
		return command.APIError("attach storage volume to bare-metal machine", err)
	}
	detail := fmt.Sprintf("Attach request accepted for storage volume %q and bare-metal machine %q.", c.params.StorageVolumeID, c.params.RentalIds[0])
	return writeAcknowledgement(cmd, &c.api, detail, result, result.StorageVolumeID, result.Message)
}

package volume

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const updateShortDesc = "Request a change to a volume's size or label"
const updateLongDesc = `Request a new size, label, or both for a storage volume.

Resizing can change storage charges and requires confirmation; pass --yes with
--json or without a terminal. A label-only update does not require confirmation.
This command does not change the volume's attachments.`

type updateCommander struct {
	api    command.API
	label  string
	sizeGB int
	yes    bool
	params hyperbolic.UpdateStorageVolumeParams
}

// NewUpdateCmd creates the volume update command.
func NewUpdateCmd() *naja.Command { return newUpdateCmd(&updateCommander{}) }

func newUpdateCmd(cmder *updateCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "update VOLUME_ID [--size-gb N] [--label LABEL]",
		Short: updateShortDesc,
		Long:  updateLongDesc,
		Example: `  hb volume update vol_123 --size-gb 512
  hb volume update vol_123 --label checkpoints --json`,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.api.AddFlags(cmd)
	command.AddYesFlag(cmd, &cmder.yes)
	cmd.Flags().NewVar(&cmder.label, "label", "", "new volume label")
	cmd.Flags().NewVar(&cmder.sizeGB, "size-gb", 0, "new volume size in GB")
	return cmd
}

func (c *updateCommander) prepare(cmd *naja.Command) error {
	yes := c.yes
	c.yes = false
	if err := naja.ExactArgs(1)(cmd, cmd.Flags().Args()); err != nil {
		return err
	}
	id, err := volumeID(cmd)
	if err != nil {
		return err
	}
	c.params = hyperbolic.UpdateStorageVolumeParams{StorageVolumeID: id}
	if cmd.Flags().Changed("label") {
		if err := validateLabel(c.label); err != nil {
			return err
		}
		label := c.label
		c.params.Label = &label
	}
	if cmd.Flags().Changed("size-gb") {
		if err := validateSize(c.sizeGB); err != nil {
			return err
		}
		sizeGB := c.sizeGB
		c.params.SizeInGb = &sizeGB
	}
	if c.params.Label == nil && c.params.SizeInGb == nil {
		return fmt.Errorf("specify --size-gb, --label, or both")
	}
	if c.params.SizeInGb == nil {
		return c.api.Prepare(cmd)
	}
	if err := c.api.PrepareGuarded(cmd, yes); err != nil {
		return err
	}
	detail := fmt.Sprintf("Resize storage volume %q to %d GB. This can change hourly storage charges; a smaller volume may not fit existing data.", id, c.sizeGB)
	if c.params.Label != nil {
		detail += fmt.Sprintf(" Also change its label to %q.", *c.params.Label)
	}
	return command.Confirm(cmd, c.api.JSON(), yes, detail)
}

func (c *updateCommander) run(cmd *naja.Command) error {
	result, err := c.api.Client.StorageVolumes.Update(cmd.Context(), c.params)
	if err != nil {
		return command.APIError("update storage volume", err)
	}
	detail := fmt.Sprintf("Update request accepted for storage volume %q.", c.params.StorageVolumeID)
	return writeAcknowledgement(cmd, &c.api, detail, result, result.StorageVolumeID, result.Message)
}

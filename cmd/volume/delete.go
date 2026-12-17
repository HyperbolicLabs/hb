package volume

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const deleteShortDesc = "Request permanent deletion of a storage volume"
const deleteLongDesc = `Request permanent deletion of a storage volume and all its data. This is not detachment.

The request requires confirmation; pass --yes with --json or without a terminal.
Check hb volume ls for the current state after the request is accepted.`

type deleteCommander struct {
	api    command.API
	yes    bool
	params hyperbolic.TerminateStorageVolumeParams
}

// NewDeleteCmd creates the volume delete command.
func NewDeleteCmd() *naja.Command { return newDeleteCmd(&deleteCommander{}) }

func newDeleteCmd(cmder *deleteCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "delete VOLUME_ID",
		Short: deleteShortDesc,
		Long:  deleteLongDesc,
		Example: `  hb volume delete vol_123
  hb volume delete vol_123 --yes --json`,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.api.AddFlags(cmd)
	command.AddYesFlag(cmd, &cmder.yes)
	return cmd
}

func (c *deleteCommander) prepare(cmd *naja.Command) error {
	yes := c.yes
	c.yes = false
	if err := naja.ExactArgs(1)(cmd, cmd.Flags().Args()); err != nil {
		return err
	}
	id, err := volumeID(cmd)
	if err != nil {
		return err
	}
	if err := c.api.PrepareGuarded(cmd, yes); err != nil {
		return err
	}
	c.params = hyperbolic.TerminateStorageVolumeParams{StorageVolumeID: id}
	detail := fmt.Sprintf("Delete storage volume %q? This permanently deletes the volume and its data.", id)
	return command.Confirm(cmd, c.api.JSON(), yes, detail)
}

func (c *deleteCommander) run(cmd *naja.Command) error {
	result, err := c.api.Client.StorageVolumes.Terminate(cmd.Context(), c.params)
	if err != nil {
		return command.APIError("delete storage volume", err)
	}
	detail := fmt.Sprintf("Deletion requested for storage volume %q.", c.params.StorageVolumeID)
	return writeAcknowledgement(cmd, &c.api, detail, result, result.StorageVolumeID, result.Message)
}

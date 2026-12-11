package volume

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const terminateShortDesc = "Request permanent deletion of a storage volume"
const terminateLongDesc = `Request termination of a storage volume, permanently deleting its data.

The request requires confirmation. An acknowledgement does not mean cleanup
has finished; check hb volume list for the current state.`

type terminateCommander struct {
	api    command.API
	yes    bool
	params hyperbolic.TerminateStorageVolumeParams
}

// NewTerminateCmd creates the volume terminate command.
func NewTerminateCmd() *naja.Command { return newTerminateCmd(&terminateCommander{}) }

func newTerminateCmd(cmder *terminateCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "terminate VOLUME_ID",
		Short: terminateShortDesc,
		Long:  terminateLongDesc,
		Args:  naja.ExactArgs(1),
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

func (c *terminateCommander) prepare(cmd *naja.Command) error {
	yes := c.yes
	c.yes = false
	id, err := volumeID(cmd)
	if err != nil {
		return err
	}
	if err := c.api.Prepare(cmd); err != nil {
		return err
	}
	c.params = hyperbolic.TerminateStorageVolumeParams{StorageVolumeID: id}
	detail := fmt.Sprintf("Terminate storage volume %q. This permanently deletes the volume and its data.", id)
	return command.Confirm(cmd, c.api.JSON(), yes, detail)
}

func (c *terminateCommander) run(cmd *naja.Command) error {
	result, err := c.api.Client.StorageVolumes.Terminate(cmd.Context(), c.params)
	if err != nil {
		return command.APIError("terminate storage volume", err)
	}
	detail := fmt.Sprintf("Termination request accepted for storage volume %q.", c.params.StorageVolumeID)
	return writeAcknowledgement(cmd, &c.api, detail, result, result.StorageVolumeID, result.Message)
}

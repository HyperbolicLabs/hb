package volume

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const lsShortDesc = "List your storage volumes"
const lsLongDesc = "List your network storage volumes, including their status and attached machines."

type lsCommander struct {
	api command.API
}

// NewLsCmd creates the volume ls command.
func NewLsCmd() *naja.Command { return newLsCmd(&lsCommander{}) }

func newLsCmd(cmder *lsCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   lsShortDesc,
		Long:    lsLongDesc,
		Args:    naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.api.AddFlags(cmd)
	return cmd
}

func (c *lsCommander) prepare(cmd *naja.Command) error { return c.api.Prepare(cmd) }

func (c *lsCommander) run(cmd *naja.Command) error {
	volumes, err := c.api.Client.StorageVolumes.List(cmd.Context())
	if err != nil {
		return command.APIError("list storage volumes", err)
	}
	if c.api.JSON() {
		return command.WriteJSON(cmd, volumes)
	}
	if len(volumes) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No storage volumes found.")
		return err
	}
	out := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(out, "VOLUME ID\tLABEL\tREGION\tSIZE (GB)\tSTATUS\tUS CENTS/HOUR\tATTACHED MACHINES"); err != nil {
		return err
	}
	for _, volume := range volumes {
		if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%d\t%s\t%g\t%s\n",
			volume.StorageVolumeID, volume.Label, volume.Region, volume.SizeInGb, volume.Status, volume.CostPerHourCents, strings.Join(volume.AttachedRentalIds, ", ")); err != nil {
			return err
		}
	}
	return out.Flush()
}

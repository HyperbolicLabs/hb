package volume

import (
	"fmt"
	"text/tabwriter"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const optionsShortDesc = "Show storage volume options and prices"
const optionsLongDesc = `Show regions, maximum sizes and hourly prices for network storage volumes.

Availability and prices are snapshots, not guarantees.`

type optionsCommander struct {
	api command.API
}

// NewOptionsCmd creates the volume options command.
func NewOptionsCmd() *naja.Command { return newOptionsCmd(&optionsCommander{}) }

func newOptionsCmd(cmder *optionsCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "options",
		Short: optionsShortDesc,
		Long:  optionsLongDesc,
		Args:  naja.NoArgs,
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

func (c *optionsCommander) prepare(cmd *naja.Command) error { return c.api.Prepare(cmd) }

func (c *optionsCommander) run(cmd *naja.Command) error {
	options, err := c.api.Client.StorageVolumes.Options(cmd.Context())
	if err != nil {
		return command.APIError("list storage volume options", err)
	}
	if c.api.JSON() {
		return command.WriteJSON(cmd, options)
	}
	if len(options) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No storage volume options are available.")
		return err
	}
	out := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(out, "REGION\tMAX SIZE (GB)\tPRICE (US CENTS/GB/HOUR)"); err != nil {
		return err
	}
	for _, option := range options {
		if _, err := fmt.Fprintf(out, "%s\t%d\t%g\n", option.Region, option.MaxSizeInGb, option.CostPerGbHourCents); err != nil {
			return err
		}
	}
	return out.Flush()
}

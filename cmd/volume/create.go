package volume

import (
	"crypto/rand"
	"fmt"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const createShortDesc = "Request a billable storage volume"
const createLongDesc = `Request a network storage volume in a specific region.

Use hb volume options to check region availability, size limits and hourly prices.
A unique label is generated if --label is omitted. Creation requires confirmation;
pass --yes with --json or without a terminal. Check hb volume ls for the current state.`

const createSizeStepGB = 256

type createCommander struct {
	api    command.API
	label  string
	region string
	sizeGB int
	yes    bool
	params hyperbolic.CreateStorageVolumeParams
}

// NewCreateCmd creates the volume create command.
func NewCreateCmd() *naja.Command { return newCreateCmd(&createCommander{}) }

func newCreateCmd(cmder *createCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "create --region REGION --size-gb N [--label LABEL]",
		Short:   createShortDesc,
		Long:    createLongDesc,
		Example: "  hb volume create --region us-central-1 --size-gb 256 --label training-data",
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.api.AddFlags(cmd)
	command.AddYesFlag(cmd, &cmder.yes)
	cmd.Flags().NewVar(&cmder.label, "label", "", "volume label (default: unique generated label)")
	cmd.Flags().NewVar(&cmder.region, "region", "", "region from hb volume options (required)")
	cmd.Flags().NewVar(&cmder.sizeGB, "size-gb", 0, "volume size in GB, in increments of 256 GB (required)")
	return cmd
}

func (c *createCommander) prepare(cmd *naja.Command) error {
	yes := c.yes
	c.yes = false
	if err := naja.NoArgs(cmd, cmd.Flags().Args()); err != nil {
		return err
	}
	region := strings.TrimSpace(c.region)
	if region == "" {
		return fmt.Errorf("--region is required; see `hb volume options`")
	}
	if err := validateSize(c.sizeGB); err != nil {
		return err
	}
	if c.sizeGB%createSizeStepGB != 0 {
		return fmt.Errorf("--size-gb must be a multiple of %d GB when creating a volume", createSizeStepGB)
	}
	label := c.label
	if !cmd.Flags().Changed("label") {
		label = "hb-volume-" + rand.Text()
	}
	if err := validateLabel(label); err != nil {
		return err
	}
	if err := c.api.PrepareGuarded(cmd, yes); err != nil {
		return err
	}
	c.params = hyperbolic.CreateStorageVolumeParams{Label: label, Region: region, SizeInGb: c.sizeGB}
	detail := fmt.Sprintf("Create storage volume %q (%d GB in %q). Hourly storage charges apply; see `hb volume options` for prices.", label, c.sizeGB, region)
	if yes {
		// The submitted label must be visible even when no prompt is shown.
		_, err := fmt.Fprintln(cmd.ErrOrStderr(), detail)
		return err
	}
	return command.Confirm(cmd, c.api.JSON(), yes, detail)
}

func (c *createCommander) run(cmd *naja.Command) error {
	result, err := c.api.Client.StorageVolumes.Create(cmd.Context(), c.params)
	if err != nil {
		reconcile := fmt.Sprintf("check `hb volume ls --json` against the same API for label %q in region %q (a missing match is not proof of failure)", c.params.Label, c.params.Region)
		return command.MutationError("create storage volume", err, reconcile)
	}
	target := fmt.Sprintf("storage volume %q", c.params.Label)
	if result.StorageVolumeID != "" {
		target += fmt.Sprintf(" (ID %s)", result.StorageVolumeID)
	}
	return writeAcknowledgement(cmd, &c.api, "Create request accepted for "+target+".", result, result.StorageVolumeID, result.Message)
}

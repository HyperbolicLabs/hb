// Package compute contains commands for working with GPU machines.
package compute

import "github.com/naja-go/naja"

const computeShortDesc = "Discover available GPU machines"

const computeLongDesc = `Find GPU machines by model, size and region. Browse without an API key.`

// NewComputeCmd creates the compute service command group.
func NewComputeCmd() *naja.Command {
	cmd := &naja.Command{
		Use:     "compute",
		Short:   computeShortDesc,
		Long:    computeLongDesc,
		Example: "  hb compute discover h100",
	}
	cmd.AddCommand(NewDiscoverCmd())
	return cmd
}

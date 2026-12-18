// Package compute contains commands for working with GPU machines.
package compute

import (
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const computeShortDesc = "Discover, rent and manage GPU machines"

const computeLongDesc = `Discover, rent and manage GPU machines.

Browse availability without a credential. For other commands, run hb login
or hb account key set. Find machine IDs with hb compute ls (active) or
hb compute history (ended).`

const credentialHint = "run `hb login`, run `hb account key set`, or set HYPERBOLIC_API_KEY"

// NewComputeCmd creates the compute service command group.
func NewComputeCmd() *naja.Command {
	cmd := &naja.Command{
		Use:   "compute",
		Short: computeShortDesc,
		Long:  computeLongDesc,
		Example: `  hb compute discover h100
  hb compute rent h100 --wait
  hb compute ls
  hb compute ssh ID`,
		Args: naja.NoArgs,
		RunE: func(cmd *naja.Command, _ []string) error { return cmd.Help() },
	}
	command.AddGroup(cmd, "Availability", NewDiscoverCmd())
	command.AddGroup(cmd, "Manage", NewRentCmd(), NewLsCmd(), NewHistoryCmd(), NewShowCmd(), NewWaitCmd(), NewTerminateCmd())
	command.AddGroup(cmd, "Connect", NewSSHCmd(), NewExecCmd(), NewCpCmd(), NewForwardCmd())
	return cmd
}

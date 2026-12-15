// Package cmd assembles the hb command tree.
package cmd

import (
	"charm.land/lipgloss/v2"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd/account"
	"github.com/HyperbolicLabs/hb/cmd/gpus"
	"github.com/HyperbolicLabs/hb/cmd/rentals"
	"github.com/HyperbolicLabs/hb/cmd/sshkey"
	"github.com/HyperbolicLabs/hb/cmd/version"
	"github.com/HyperbolicLabs/hb/cmd/volume"
	"github.com/HyperbolicLabs/hb/internal/ui"
	"github.com/HyperbolicLabs/hb/pkg/utils"
)

// NewRootCmd creates the root Naja command for the hb Hyperbolic CLI.
func NewRootCmd() *naja.Command {
	root := &naja.Command{
		Use:   "hb",
		Short: "The Hyperbolic CLI",
		Long: `The Hyperbolic CLI

Environment:
  HYPERBOLIC_API_KEY  Overrides the key saved by hb account key set.
  HYPERBOLIC_API_URL  Default for --api-url.
  NO_COLOR            Print plain output with no colors or borders.
  CLICOLOR_FORCE      Style output even when it is not a terminal.`,
		Version: utils.Version,
		// A failed API call is not a usage mistake, so do not answer it with the usage text.
		SilenceUsage: true,
		Args:         naja.NoArgs,
		RunE: func(cmd *naja.Command, _ []string) error {
			_, err := lipgloss.Fprintln(cmd.OutOrStdout(), ui.Banner(utils.Version))
			return err
		},
	}
	root.SetVersionTemplate("{{.Version}}\n")

	root.AddCommand(
		account.NewAccountCmd(),
		gpus.NewGpusCmd(),
		rentals.NewRentalsCmd(),
		rentals.NewStatusCmd(),
		rentals.NewWaitCmd(),
		rentals.NewSSHCmd(),
		rentals.NewExecCmd(),
		rentals.NewCpCmd(),
		rentals.NewForwardCmd(),
		rentals.NewTerminateCmd(),
		sshkey.NewSSHKeyCmd(),
		version.NewVersionCmd(),
		volume.NewVolumeCmd(),
	)
	return root
}

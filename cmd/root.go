// Package cmd assembles the hb command tree.
package cmd

import (
	"charm.land/lipgloss/v2"
	"github.com/naja-go/gpflag"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd/account"
	"github.com/HyperbolicLabs/hb/cmd/compute"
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
		compute.NewComputeCmd(),
		rentals.NewRentalsCmd(),
		sshkey.NewSSHKeyCmd(),
		version.NewVersionCmd(),
		volume.NewVolumeCmd(),
	)
	// Help and shell completion parse a leaf's flags but skip its prepare
	// hook. Don't let a preview authorize a later write on the same tree.
	help := root.HelpFunc()
	root.SetHelpFunc(func(cmd *naja.Command, args []string) {
		help(cmd, args)
		resetPreviewFlags(cmd)
	})
	root.PersistentPostRun = func(cmd *naja.Command, args []string) {
		if cmd.Name() == naja.ShellCompRequestCmd && len(args) > 0 {
			// The last word is still being completed, not part of the command.
			if leaf, _, err := root.Find(args[:len(args)-1]); err == nil {
				resetPreviewFlags(leaf)
			}
		}
	}
	return root
}

func resetPreviewFlags(cmd *naja.Command) {
	cmd.Flags().Visit(func(flag *gpflag.Flag) {
		_ = flag.Value.Set(flag.DefValue)
		flag.Changed = false
	})
}

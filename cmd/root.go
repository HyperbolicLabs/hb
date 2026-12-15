// Package cmd assembles the hb command tree.
package cmd

import (
	"fmt"
	"strings"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd/account"
	"github.com/HyperbolicLabs/hb/cmd/cp"
	"github.com/HyperbolicLabs/hb/cmd/exec"
	"github.com/HyperbolicLabs/hb/cmd/forward"
	"github.com/HyperbolicLabs/hb/cmd/gpus"
	"github.com/HyperbolicLabs/hb/cmd/rent"
	"github.com/HyperbolicLabs/hb/cmd/ssh"
	"github.com/HyperbolicLabs/hb/cmd/sshkey"
	"github.com/HyperbolicLabs/hb/cmd/status"
	"github.com/HyperbolicLabs/hb/cmd/terminate"
	"github.com/HyperbolicLabs/hb/cmd/version"
	"github.com/HyperbolicLabs/hb/cmd/volume"
	"github.com/HyperbolicLabs/hb/cmd/wait"
	"github.com/HyperbolicLabs/hb/internal/ui"
	"github.com/HyperbolicLabs/hb/pkg/utils"
)

const rootShortDesc = "Rent and use GPU machines on Hyperbolic"

const rootLongDesc = `The Hyperbolic CLI — rent and use GPU machines`

const rootHelpFooter = `
Also: help, completion, version (--version for the version alone)
Run hb <command> --help for examples and options.

Environment:
  HYPERBOLIC_API_KEY  Overrides the key saved by hb account key set.
  HYPERBOLIC_API_URL  Default for --api-url.
  NO_COLOR            Print plain output with no colors or borders.
  CLICOLOR_FORCE      Style output even when it is not a terminal.`

// NewRootCmd creates the root Naja command for the hb Hyperbolic CLI.
func NewRootCmd() *naja.Command {
	root := &naja.Command{
		Use:     "hb",
		Short:   rootShortDesc,
		Long:    rootLongDesc,
		Version: utils.Version,
		// A failed API call is not a usage mistake.
		SilenceUsage: true,
		Args:         naja.NoArgs,
		RunE: func(cmd *naja.Command, _ []string) error {
			return ui.Banner(cmd.OutOrStdout(), utils.Version)
		},
	}
	root.SetVersionTemplate("{{.Version}}\n")

	// Describe the workflow in registration order without changing Naja's
	// global command sorting or duplicating the commands' usage strings.
	var help strings.Builder
	help.WriteString(root.Long + "\n")
	group := func(title string, commands ...*naja.Command) {
		root.AddCommand(commands...)
		fmt.Fprintf(&help, "\n%s\n", title)
		for _, c := range commands {
			fmt.Fprintf(&help, "  %-25s  %s\n", c.Use, c.Short)
		}
	}
	group("Rentals",
		gpus.NewGpusCmd(), rent.NewRentCmd(), status.NewStatusCmd(),
		wait.NewWaitCmd(), terminate.NewTerminateCmd())
	group("Work on a rental",
		ssh.NewSSHCmd(), exec.NewExecCmd(), cp.NewCpCmd(), forward.NewForwardCmd())
	group("Access and resources",
		account.NewAccountCmd(), sshkey.NewSSHKeyCmd(), volume.NewVolumeCmd())
	root.AddCommand(version.NewVersionCmd())
	help.WriteString(rootHelpFooter)

	defaultHelp := root.HelpFunc()
	root.SetHelpFunc(func(c *naja.Command, args []string) {
		if c != root {
			defaultHelp(c, args)
			return
		}
		_, _ = fmt.Fprintln(c.OutOrStdout(), help.String())
	})
	return root
}

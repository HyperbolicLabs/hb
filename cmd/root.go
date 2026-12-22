// Package cmd assembles the hb command tree.
package cmd

import (
	"fmt"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd/account"
	"github.com/HyperbolicLabs/hb/cmd/compute"
	"github.com/HyperbolicLabs/hb/cmd/kubernetes"
	"github.com/HyperbolicLabs/hb/cmd/login"
	"github.com/HyperbolicLabs/hb/cmd/logout"
	"github.com/HyperbolicLabs/hb/cmd/sshkey"
	"github.com/HyperbolicLabs/hb/cmd/version"
	"github.com/HyperbolicLabs/hb/cmd/volume"
	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/ui"
	"github.com/HyperbolicLabs/hb/pkg/utils"
)

const rootShortDesc = "The Hyperbolic CLI"

const rootEnvironment = `
Environment:
  HYPERBOLIC_API_KEY         Overrides a saved API key or sign-in.
  HYPERBOLIC_API_URL         Default for --api-url.
  HYPERBOLIC_OIDC_ISSUER     Sign-in issuer hb login uses.
  HYPERBOLIC_OIDC_CLIENT_ID  OAuth client ID hb login uses.
  NO_COLOR                   Print plain output with no colors or borders.
  CLICOLOR_FORCE             Style output even when it is not a terminal.`

// NewRootCmd creates the root Naja command for the hb Hyperbolic CLI.
func NewRootCmd() *naja.Command {
	root := &naja.Command{
		Use:     "hb",
		Short:   rootShortDesc,
		Version: utils.Version,
		// A failed API call is not a usage mistake, so do not answer it with the usage text.
		SilenceUsage: true,
		Args:         naja.NoArgs,
		RunE: func(cmd *naja.Command, _ []string) error {
			return ui.Banner(cmd.OutOrStdout(), utils.Version)
		},
	}
	root.SetVersionTemplate("{{.Version}}\n")

	command.AddGroup(root, "Services", compute.NewComputeCmd(), kubernetes.NewKubernetesCmd())
	command.AddGroup(root, "Access and resources", account.NewAccountCmd(), login.NewLoginCmd(), logout.NewLogoutCmd(), sshkey.NewSSHKeyCmd(), volume.NewVolumeCmd())
	command.AddGroup(root, "CLI", version.NewVersionCmd())
	root.SetHelpCommandGroupID("CLI")
	root.SetCompletionCommandGroupID("CLI")

	help := root.HelpFunc()
	root.SetHelpFunc(func(cmd *naja.Command, args []string) {
		help(cmd, args)
		if cmd == root {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), rootEnvironment)
		}
	})
	return root
}

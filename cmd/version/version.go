package version

import (
	"fmt"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/pkg/utils"
)

// NewVersionCmd creates the command that prints the CLI's build information.
func NewVersionCmd() *naja.Command {
	return &naja.Command{
		Use:   "version",
		Short: "Print the CLI version and build information",
		Args:  naja.NoArgs,
		RunE: func(cmd *naja.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "Version: %s\nSha: %s\nBuilt at: %s\n", utils.Version, utils.Commit, utils.BuildTime)
			return err
		},
	}
}

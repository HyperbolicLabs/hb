package kubernetes

import (
	"fmt"
	"unicode/utf8"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const renameShortDesc = "Change a Kubernetes cluster's display name"
const renameLongDesc = `Change the cluster's display name without changing its ID.
Pass an empty display name ("") to clear it.`

type renameCommander struct {
	api    command.API
	params hyperbolic.RenameKubernetesClusterParams
}

// NewRenameCmd creates the cluster rename command.
func NewRenameCmd() *naja.Command { return newRenameCmd(&renameCommander{}) }

func newRenameCmd(c *renameCommander) *naja.Command {
	cmd := &naja.Command{
		Use:               "rename CLUSTER DISPLAY_NAME",
		Short:             renameShortDesc,
		Long:              renameLongDesc,
		ValidArgsFunction: naja.NoFileCompletions,
		RunE:              func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	configureFlags(cmd, &c.api, c.prepare, nil)
	return cmd
}

func (c *renameCommander) prepare(cmd *naja.Command) error {
	args := cmd.Flags().Args()
	if err := naja.ExactArgs(2)(cmd, args); err != nil {
		return err
	}
	if err := validateLabel("CLUSTER", args[0]); err != nil {
		return err
	}
	if utf8.RuneCountInString(args[1]) > 63 {
		return fmt.Errorf("DISPLAY_NAME must be at most 63 characters")
	}
	c.params = hyperbolic.RenameKubernetesClusterParams{Name: args[0], DisplayName: args[1]}
	return c.api.Prepare(cmd)
}

func (c *renameCommander) run(cmd *naja.Command) error {
	result, err := c.api.Client.Kubernetes.RenameCluster(cmd.Context(), c.params)
	if err != nil {
		return command.APIError("rename Kubernetes cluster", err)
	}
	detail := fmt.Sprintf("Display name for %q set to %q.", c.params.Name, c.params.DisplayName)
	if c.params.DisplayName == "" {
		detail = fmt.Sprintf("Display name for %q cleared.", c.params.Name)
	}
	return report(cmd, &c.api, detail, result)
}

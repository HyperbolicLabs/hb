package kubernetes

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const deleteShortDesc = "Delete a Kubernetes cluster and all its nodes"
const deleteLongDesc = `Permanently delete a cluster and its nodes. Billing stops when the request
succeeds, even if teardown continues in the background.
Pass --yes in scripts or with --json.`

type deleteCommander struct {
	api command.API
	id  string
	yes bool
}

// NewDeleteCmd creates the cluster deletion command.
func NewDeleteCmd() *naja.Command { return newDeleteCmd(&deleteCommander{}) }

func newDeleteCmd(c *deleteCommander) *naja.Command {
	cmd := &naja.Command{
		Use:               "delete CLUSTER",
		Short:             deleteShortDesc,
		Long:              deleteLongDesc,
		ValidArgsFunction: naja.NoFileCompletions,
		RunE:              func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	configureFlags(cmd, &c.api, c.prepare, &c.yes)
	return cmd
}

func (c *deleteCommander) prepare(cmd *naja.Command) error {
	id, err := clusterID(cmd)
	if err != nil {
		return err
	}
	if err := c.api.PrepareGuarded(cmd, c.yes); err != nil {
		return err
	}
	c.id = id
	return command.Confirm(cmd, c.api.JSON(), c.yes, fmt.Sprintf("Permanently delete Kubernetes cluster %q and all its nodes?", id))
}

func (c *deleteCommander) run(cmd *naja.Command) error {
	result, err := c.api.Client.Kubernetes.DeleteCluster(cmd.Context(), hyperbolic.DeleteKubernetesClusterParams{Name: c.id})
	if err != nil {
		return command.APIError("delete Kubernetes cluster", err)
	}
	detail := fmt.Sprintf("Deletion accepted for cluster %q. Billing has stopped.", c.id)
	if result.CleanupPending {
		detail += " Cleanup is still pending."
	}
	return report(cmd, &c.api, detail, result)
}

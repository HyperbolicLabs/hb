package kubernetes

import (
	"fmt"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const showShortDesc = "Show a Kubernetes cluster and its node groups"
const showLongDesc = `Show a cluster by its ID. Check its Ready condition before using it,
and look up the server-assigned node group name before scaling.`

type showCommander struct {
	api command.API
	id  string
}

// NewShowCmd creates the cluster detail command.
func NewShowCmd() *naja.Command { return newShowCmd(&showCommander{}) }

func newShowCmd(c *showCommander) *naja.Command {
	cmd := &naja.Command{
		Use:               "show CLUSTER",
		Short:             showShortDesc,
		Long:              showLongDesc,
		ValidArgsFunction: naja.NoFileCompletions,
		RunE:              func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	configureFlags(cmd, &c.api, c.prepare, nil)
	return cmd
}

func (c *showCommander) prepare(cmd *naja.Command) error {
	id, err := clusterID(cmd)
	if err != nil {
		return err
	}
	c.id = id
	return c.api.Prepare(cmd)
}

func (c *showCommander) run(cmd *naja.Command) error {
	cluster, err := c.api.Client.Kubernetes.GetCluster(cmd.Context(), hyperbolic.GetKubernetesClusterParams{Name: c.id})
	if err != nil {
		return command.APIError("show Kubernetes cluster", err)
	}
	if c.api.JSON() {
		return command.WriteJSON(cmd, cluster)
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), describeCluster(cmd, cluster))
	return err
}

func describeCluster(cmd *naja.Command, cluster *hyperbolic.KubernetesClusterWithOwner) string {
	var out strings.Builder
	name := "-"
	if a := cluster.Metadata.Annotations; a != nil {
		name = display((*a)["hyperbolic.ai/display-name"])
	}
	phase, version, endpoint := "-", optional(cluster.Spec.KubernetesVersion), "-"
	poolStatus := map[string]hyperbolic.KubernetesClusterNodePoolStatus{}
	status := cluster.Status
	if status != nil {
		phase, endpoint = optional(status.Phase), optional(status.ControlPlaneEndpoint)
		if status.KubernetesVersion != nil {
			version = optional(status.KubernetesVersion)
		}
		if status.Pools != nil {
			for _, pool := range *status.Pools {
				poolStatus[pool.Name] = pool
			}
		}
	}
	if cluster.Metadata.DeletionTimestamp != nil {
		phase = "Terminating"
	}
	fmt.Fprintf(&out, "Cluster: %s\nDisplay name: %s\nStatus: %s\nKubernetes version: %s\nAPI endpoint: %s",
		display(cluster.Metadata.Name), name, phase, version, endpoint)
	if pools := cluster.Spec.Pools; pools != nil && len(*pools) > 0 {
		cols := []ui.Column{{Header: "POOL"}, {Header: "REGION"}, {Header: "GPU"}, {Header: "GPUS/NODE", Right: true}, {Header: "NODES (READY/DESIRED)"}, {Header: "BLOCKED REASON"}}
		rows := make([][]ui.Cell, 0, len(*pools))
		for _, pool := range *pools {
			observed := poolStatus[pool.Name]
			ready := "-"
			if observed.ReadyNodes != nil {
				ready = fmt.Sprint(*observed.ReadyNodes)
			}
			region := pool.Region
			if observed.Region != nil {
				region = observed.Region
			}
			rows = append(rows, []ui.Cell{{Text: display(pool.Name), Tone: ui.Strong}, {Text: optional(region)}, {Text: optional(pool.GPU.Type)},
				{Text: fmt.Sprint(pool.GPU.Count)}, {Text: fmt.Sprintf("%s/%d", ready, pool.NodeCount)}, {Text: optional(observed.BlockedReason)}})
		}
		fmt.Fprintf(&out, "\n\nNode groups\n%s", table(cmd, cols, rows))
	}
	if status != nil && status.Conditions != nil && len(*status.Conditions) > 0 {
		cols := []ui.Column{{Header: "CONDITION"}, {Header: "STATUS"}, {Header: "MESSAGE"}}
		rows := make([][]ui.Cell, 0, len(*status.Conditions))
		for _, cond := range *status.Conditions {
			rows = append(rows, []ui.Cell{{Text: display(cond.Type)}, {Text: display(cond.Status)}, {Text: display(cond.Message)}})
		}
		fmt.Fprintf(&out, "\n\nConditions\n%s", table(cmd, cols, rows))
	}
	return out.String()
}

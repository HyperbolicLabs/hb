package kubernetes

import (
	"errors"
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const scaleShortDesc = "Resize a Kubernetes node group"
const scaleLongDesc = `Set the desired number of workers in a node group. Use show to find the
server-assigned pool ID. hb reads the current desired count before scaling unless
--expected-nodes is supplied. If the count changed, review it before retrying.

New nodes are billable as they join. Scaling down removes workers. To withdraw
an increase waiting for capacity, use --cancel with the count to return to.
Pass --yes in scripts or with --json.`

type scaleCommander struct {
	api             command.API
	yes, cancel     bool
	nodes, expected int
	confirmYes      bool
	haveExpected    bool
	params          hyperbolic.ScaleKubernetesNodePoolParams
}

// NewScaleCmd creates the node-group resize command.
func NewScaleCmd() *naja.Command { return newScaleCmd(&scaleCommander{}) }

func newScaleCmd(c *scaleCommander) *naja.Command {
	cmd := &naja.Command{
		Use:               "scale CLUSTER POOL --nodes N",
		Short:             scaleShortDesc,
		Long:              scaleLongDesc,
		ValidArgsFunction: naja.NoFileCompletions,
		RunE:              func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	cmd.Flags().NewVar(&c.nodes, "nodes", 0, "desired worker count, 1–64 (required)")
	cmd.Flags().NewVar(&c.expected, "expected-nodes", 0, "last observed desired count (default: read from the cluster)")
	cmd.Flags().NewVar(&c.cancel, "cancel", false, "withdraw a scale-up waiting for capacity")
	configureFlags(cmd, &c.api, c.prepare, &c.yes, "nodes", "expected-nodes", "cancel")
	return cmd
}

func validateNodeCount(count int) error {
	if count < 1 || count > 64 {
		return errors.New("--nodes must be between 1 and 64")
	}
	return nil
}

func (c *scaleCommander) prepare(cmd *naja.Command) error {
	args := cmd.Flags().Args()
	if err := naja.ExactArgs(2)(cmd, args); err != nil {
		return err
	}
	if err := validateLabel("CLUSTER", args[0]); err != nil {
		return err
	}
	if err := validateLabel("POOL", args[1]); err != nil {
		return err
	}
	if err := validateNodeCount(c.nodes); err != nil {
		return err
	}
	c.haveExpected = cmd.Flags().Changed("expected-nodes")
	if c.haveExpected && (c.expected < 0 || int64(c.expected) > (1<<53)-1) {
		return errors.New("--expected-nodes must be a non-negative safe integer")
	}
	c.params = hyperbolic.ScaleKubernetesNodePoolParams{
		Name: args[0], PoolName: args[1], NodeCount: c.nodes, ExpectedNodeCount: c.expected,
	}
	if c.cancel {
		c.params.Cancel = hyperbolic.Ptr(true)
		if c.haveExpected && c.nodes >= c.expected {
			return errors.New("--cancel requires --nodes lower than the pending desired count")
		}
	}
	c.confirmYes = c.yes
	return c.api.PrepareGuarded(cmd, c.confirmYes)
}

func (c *scaleCommander) run(cmd *naja.Command) error {
	params := c.params
	if !c.haveExpected {
		count, err := c.currentCount(cmd, params)
		if err != nil {
			return err
		}
		params.ExpectedNodeCount = count
	}
	detail := fmt.Sprintf("Scale cluster %q pool %q from %d to %d workers. New workers are billable; reducing the count removes workers.",
		params.Name, params.PoolName, params.ExpectedNodeCount, params.NodeCount)
	if params.Cancel != nil {
		if params.NodeCount >= params.ExpectedNodeCount {
			return errors.New("--cancel requires --nodes lower than the pending desired count")
		}
		detail = fmt.Sprintf("Cancel the pending scale-up of cluster %q pool %q and return to %d workers. This can remove running workers.",
			params.Name, params.PoolName, params.NodeCount)
	}
	if err := command.Confirm(cmd, c.api.JSON(), c.confirmYes, detail); err != nil {
		return err
	}
	result, err := c.api.Client.Kubernetes.ScaleNodePool(cmd.Context(), params)
	if err != nil {
		if hyperbolic.StatusCode(err) == 409 {
			return fmt.Errorf("scale Kubernetes node group: review the current count and scaling state with `hb kubernetes show %s` before retrying: %w", params.Name, err)
		}
		return command.APIError("scale Kubernetes node group", err)
	}
	detail = fmt.Sprintf("Scale request accepted for cluster %q pool %q (%d desired workers).", params.Name, params.PoolName, params.NodeCount)
	if !result.Resized {
		detail = fmt.Sprintf("Cluster %q pool %q is already set to %d workers.", params.Name, params.PoolName, params.NodeCount)
	}
	return report(cmd, &c.api, detail, result)
}

func (c *scaleCommander) currentCount(cmd *naja.Command, params hyperbolic.ScaleKubernetesNodePoolParams) (int, error) {
	cluster, err := c.api.Client.Kubernetes.GetCluster(cmd.Context(), hyperbolic.GetKubernetesClusterParams{Name: params.Name})
	if err != nil {
		return 0, command.APIError("read node group before scaling", err)
	}
	// Compare against the desired count in spec, not the number of running or ready workers.
	if cluster.Spec.Pools != nil {
		for _, pool := range *cluster.Spec.Pools {
			if pool.Name == params.PoolName {
				return pool.NodeCount, nil
			}
		}
	}
	return 0, fmt.Errorf("node group %q not found in cluster %q; run `hb kubernetes show %s` to list its groups", params.PoolName, params.Name, params.Name)
}

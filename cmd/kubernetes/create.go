package kubernetes

import (
	"errors"
	"fmt"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/google/uuid"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const createShortDesc = "Launch a billable Kubernetes cluster"
const createLongDesc = `Launch a cluster with one GPU node group. Use gpu-offers for the GPU type,
GPUs per node, region and current price. Use options for versions and add-ons.

Billing starts when the cluster is ready. Pass --yes in scripts or with --json.
Text output is the cluster ID. If the outcome is uncertain, retry with the same
--request-id and the same options against the same API, not a new request ID.`

type createCommander struct {
	api                                           command.API
	yes                                           bool
	gpu, region, pool, version, addOns, localDisk string
	usageIntent, requestID                        string
	gpusPerNode, nodes                            int
	params                                        hyperbolic.CreateKubernetesClusterParams
}

// NewCreateCmd creates the cluster launch command.
func NewCreateCmd() *naja.Command { return newCreateCmd(&createCommander{}) }

func newCreateCmd(c *createCommander) *naja.Command {
	cmd := &naja.Command{
		Use:               "create DISPLAY_NAME --gpu TYPE --gpus-per-node N --nodes N",
		Short:             createShortDesc,
		Long:              createLongDesc,
		Example:           "  hb kubernetes create training --gpu h100 --gpus-per-node 8 --nodes 2 --region us-central-1",
		ValidArgsFunction: naja.NoFileCompletions,
		RunE:              func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	flags := cmd.Flags()
	flags.NewVar(&c.gpu, "gpu", "", "canonical GPU type from gpu-offers (required)")
	flags.NewVar(&c.gpusPerNode, "gpus-per-node", 0, "GPUs per worker, matching the offer (required)")
	flags.NewVar(&c.nodes, "nodes", 0, "number of workers to launch, 1–64 (required)")
	flags.NewVar(&c.region, "region", "", "region from gpu-offers (default: cheapest offer)")
	flags.NewVar(&c.pool, "pool-label", "workers", "node group label for the request (the server assigns the ID)")
	flags.NewVar(&c.version, "kubernetes-version", "", "Kubernetes version from options (default: chosen by API)")
	flags.NewVar(&c.addOns, "add-ons", "", "comma-separated add-on names from options (default: chosen by API)")
	flags.NewVar(&c.localDisk, "local-disk", "", "worker NVMe setup: none, ephemeral or topolvm")
	flags.NewVar(&c.usageIntent, "usage-intent", "", "training, finetune, inference, notebook or custom")
	flags.NewVar(&c.requestID, "request-id", "", "UUID for this launch; reuse with the same body if the outcome is uncertain")
	configureFlags(cmd, &c.api, c.prepare, &c.yes, "gpu", "gpus-per-node", "nodes", "region", "pool-label", "kubernetes-version", "add-ons", "local-disk", "usage-intent", "request-id")
	return cmd
}

func (c *createCommander) prepare(cmd *naja.Command) error {
	args := cmd.Flags().Args()
	if err := naja.ExactArgs(1)(cmd, args); err != nil {
		return err
	}
	if err := validateLabel("DISPLAY_NAME", args[0]); err != nil {
		return err
	}
	if err := validateLabel("--pool-label", c.pool); err != nil {
		return err
	}
	if strings.TrimSpace(c.gpu) == "" {
		return errors.New("--gpu is required; see `hb kubernetes gpu-offers`")
	}
	if c.gpusPerNode < 1 || c.gpusPerNode > 8 {
		return errors.New("--gpus-per-node must be between 1 and 8 and match the offer")
	}
	if err := validateNodeCount(c.nodes); err != nil {
		return err
	}
	params := hyperbolic.CreateKubernetesClusterParams{Name: args[0]}
	params.Pool.Name, params.Pool.NodeCount = c.pool, c.nodes
	params.Pool.GPU.Type, params.Pool.GPU.Count = strings.TrimSpace(c.gpu), c.gpusPerNode
	if cmd.Flags().Changed("region") {
		region := strings.TrimSpace(c.region)
		if region == "" {
			return errors.New("--region must not be empty")
		}
		params.Pool.Region = &region
	}
	if err := c.setOptions(cmd, &params); err != nil {
		return err
	}
	var err error
	if cmd.Flags().Changed("request-id") {
		params.RequestID, err = uuid.Parse(c.requestID)
		if err != nil {
			return fmt.Errorf("--request-id must be a UUID: %w", err)
		}
	} else {
		params.RequestID, err = uuid.NewRandom()
		if err != nil {
			return fmt.Errorf("generate cluster request ID: %w", err)
		}
	}
	if err := c.api.PrepareGuarded(cmd, c.yes); err != nil {
		return err
	}
	region := "the cheapest region"
	if params.Pool.Region != nil {
		region = fmt.Sprintf("region %q", *params.Pool.Region)
	}
	detail := fmt.Sprintf("Launch Kubernetes cluster %q: %d workers, %d × %q GPUs per worker in %s.\nBilling starts when the cluster is ready; see `hb kubernetes gpu-offers` for prices.",
		params.Name, params.Pool.NodeCount, params.Pool.GPU.Count, params.Pool.GPU.Type, region)
	if err := command.Confirm(cmd, c.api.JSON(), c.yes, detail); err != nil {
		return err
	}
	c.params = params
	return nil
}

func (c *createCommander) setOptions(cmd *naja.Command, params *hyperbolic.CreateKubernetesClusterParams) error {
	flags := cmd.Flags()
	if flags.Changed("kubernetes-version") {
		version := strings.TrimSpace(c.version)
		if version == "" {
			return errors.New("--kubernetes-version must not be empty")
		}
		params.KubernetesVersion = &version
	}
	if flags.Changed("add-ons") {
		addOns := strings.Split(c.addOns, ",")
		for i, addon := range addOns {
			addOns[i] = strings.TrimSpace(addon)
			if addOns[i] == "" {
				return errors.New("--add-ons must be a comma-separated list of non-empty names")
			}
		}
		params.AddOns = &addOns
	}
	if flags.Changed("local-disk") {
		localDisk := hyperbolic.CreateKubernetesClusterParamsLocalDisk(c.localDisk)
		if !localDisk.Valid() {
			return errors.New("--local-disk must be none, ephemeral or topolvm")
		}
		params.LocalDisk = &localDisk
	}
	if flags.Changed("usage-intent") {
		intent := hyperbolic.CreateKubernetesClusterParamsUsageIntent(c.usageIntent)
		if !intent.Valid() {
			return errors.New("--usage-intent must be training, finetune, inference, notebook or custom")
		}
		params.UsageIntent = &intent
	}
	return nil
}

func (c *createCommander) run(cmd *naja.Command) error {
	// Emit the UUID before dispatch so the same request can be recovered even
	// if hb is interrupted or a response never comes back.
	id := c.params.RequestID
	if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "Kubernetes launch request ID: %s\n", id); err != nil {
		return err
	}
	result, err := c.api.Client.Kubernetes.CreateCluster(cmd.Context(), c.params)
	if err != nil {
		status := hyperbolic.StatusCode(err)
		if status == 0 || status >= 500 {
			return fmt.Errorf("if retrying, use --request-id %s with the same arguments and API: %w", id, command.APIError("create Kubernetes cluster", err))
		}
		return command.APIError("create Kubernetes cluster", err)
	}
	if result.Metadata.Name == "" {
		return fmt.Errorf("create Kubernetes cluster: API returned no cluster ID; retry with --request-id %s and the same arguments and API", id)
	}
	return report(cmd, &c.api, display(result.Metadata.Name), result)
}

package kubernetes

import (
	"fmt"
	"io"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const kubeconfigShortDesc = "Print the cluster's SSO kubeconfig"
const kubeconfigLongDesc = `Print the SSO kubeconfig as YAML to stdout without modifying ~/.kube/config.
The kubeconfig uses kubelogin and browser sign-in, not a machine credential.
With --json, the kubeconfig field is null while the control plane is coming up.`

type kubeconfigCommander struct {
	api command.API
	id  string
}

// NewKubeconfigCmd creates the kubeconfig download command.
func NewKubeconfigCmd() *naja.Command { return newKubeconfigCmd(&kubeconfigCommander{}) }

func newKubeconfigCmd(c *kubeconfigCommander) *naja.Command {
	cmd := &naja.Command{
		Use:               "kubeconfig CLUSTER",
		Short:             kubeconfigShortDesc,
		Long:              kubeconfigLongDesc,
		ValidArgsFunction: naja.NoFileCompletions,
		RunE:              func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	configureFlags(cmd, &c.api, c.prepare, nil)
	return cmd
}

func (c *kubeconfigCommander) prepare(cmd *naja.Command) error {
	id, err := clusterID(cmd)
	if err != nil {
		return err
	}
	c.id = id
	return c.api.Prepare(cmd)
}

func (c *kubeconfigCommander) run(cmd *naja.Command) error {
	result, err := c.api.Client.Kubernetes.Kubeconfig(cmd.Context(), hyperbolic.GetKubernetesKubeconfigParams{Name: c.id})
	if err != nil {
		if hyperbolic.StatusCode(err) == 412 {
			return fmt.Errorf("cluster %q does not support downloadable SSO kubeconfig: %w", c.id, err)
		}
		return command.APIError("get Kubernetes kubeconfig", err)
	}
	if !result.Kubeconfig.IsSpecified() {
		return fmt.Errorf("get Kubernetes kubeconfig: API response is missing the kubeconfig field")
	}
	if c.api.JSON() {
		return command.WriteJSON(cmd, result)
	}
	if result.Kubeconfig.IsNull() {
		return fmt.Errorf("kubeconfig for %q is not ready; check `hb kubernetes show %s` and try again", c.id, c.id)
	}
	_, err = io.WriteString(cmd.OutOrStdout(), result.Kubeconfig.GetOrEmpty())
	return err
}

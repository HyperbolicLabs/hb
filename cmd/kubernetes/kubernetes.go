// Package kubernetes manages Hyperbolic's managed Kubernetes clusters.
package kubernetes

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const kubernetesShortDesc = "Manage Kubernetes clusters"
const kubernetesLongDesc = `Launch and manage Hyperbolic Kubernetes clusters.

Use gpu-offers and options before creating a cluster. Use the cluster ID from
ls (not its display name) with show, kubeconfig, rename, scale and delete.`

// NewKubernetesCmd creates the Kubernetes command group.
func NewKubernetesCmd() *naja.Command {
	cmd := &naja.Command{
		Use:   "kubernetes",
		Short: kubernetesShortDesc,
		Long:  kubernetesLongDesc,
		Args:  naja.NoArgs,
		RunE:  func(cmd *naja.Command, _ []string) error { return cmd.Help() },
	}
	command.AddGroup(cmd, "Inspect", NewLsCmd(), NewShowCmd(), NewGPUOffersCmd(), NewOptionsCmd(), NewKubeconfigCmd())
	command.AddGroup(cmd, "Manage", NewCreateCmd(), NewRenameCmd(), NewScaleCmd(), NewDeleteCmd())
	return cmd
}

// configureFlags consumes invocation-local flag state even if parsing fails or
// help skips prepare. Naja keeps both flag values and Changed between calls.
func configureFlags(cmd *naja.Command, api *command.API, prepare func(*naja.Command) error, yes *bool, extra ...string) {
	api.AddFlags(cmd)
	names := append([]string{"help", "api-url", "json", "output"}, extra...)
	if yes != nil {
		command.AddYesFlag(cmd, yes)
		names = append(names, "yes")
	}
	reset := func(cmd *naja.Command) {
		for _, name := range names {
			if f := cmd.Flags().Lookup(name); f != nil && f.Changed {
				// These flags are scalars; their own defaults always parse.
				_ = f.Value.Set(f.DefValue)
				f.Changed = false
			}
		}
	}
	cmd.PreRunE = func(cmd *naja.Command, _ []string) error {
		defer reset(cmd)
		return prepare(cmd)
	}
	cmd.SetFlagErrorFunc(func(cmd *naja.Command, err error) error {
		reset(cmd)
		return err
	})
	help := cmd.HelpFunc()
	cmd.SetHelpFunc(func(cmd *naja.Command, args []string) {
		defer reset(cmd)
		help(cmd, args)
	})
}

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

func validateLabel(label, value string) error {
	if len(value) > 63 || !dnsLabel.MatchString(value) {
		return fmt.Errorf("%s must be 1–63 lowercase letters, digits or hyphens, and start and end with a letter or digit", label)
	}
	return nil
}

func clusterID(cmd *naja.Command) (string, error) {
	args := cmd.Flags().Args()
	if err := naja.ExactArgs(1)(cmd, args); err != nil {
		return "", err
	}
	return args[0], validateLabel("CLUSTER", args[0])
}

func prepareRead(cmd *naja.Command, api *command.API) error {
	if err := naja.NoArgs(cmd, cmd.Flags().Args()); err != nil {
		return err
	}
	return api.Prepare(cmd)
}

func report(cmd *naja.Command, api *command.API, detail string, result any) error {
	if api.JSON() {
		return command.WriteJSON(cmd, result)
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), detail)
	return err
}

func table(cmd *naja.Command, columns []ui.Column, rows [][]ui.Cell) string {
	return ui.Table(columns, rows, ui.Styled(cmd.OutOrStdout()))
}

// Treat API-supplied labels and messages as data, not terminal instructions.
func display(value string) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, value)
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}

func optional(value *string) string {
	if value == nil {
		return "-"
	}
	return display(*value)
}

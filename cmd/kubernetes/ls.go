package kubernetes

import (
	"fmt"
	"strconv"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const lsShortDesc = "List your Kubernetes clusters"
const lsLongDesc = `List clusters in the current account, including those still provisioning or terminating.
Use the ID, not the display name, to manage a cluster.`

type lsCommander struct{ api command.API }

// NewLsCmd creates the cluster list command.
func NewLsCmd() *naja.Command { return newLsCmd(&lsCommander{}) }

func newLsCmd(c *lsCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   lsShortDesc,
		Long:    lsLongDesc,
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	configureFlags(cmd, &c.api, c.prepare, nil)
	return cmd
}

func (c *lsCommander) prepare(cmd *naja.Command) error { return prepareRead(cmd, &c.api) }

func (c *lsCommander) run(cmd *naja.Command) error {
	clusters, err := c.api.Client.Kubernetes.ListClusters(cmd.Context())
	if err != nil {
		return command.APIError("list Kubernetes clusters", err)
	}
	if c.api.JSON() {
		return command.WriteJSON(cmd, clusters)
	}
	if len(clusters) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No Kubernetes clusters found.")
		return err
	}
	cols := []ui.Column{{Header: "ID"}, {Header: "DISPLAY NAME"}, {Header: "STATUS"}, {Header: "WORKERS (READY/DESIRED)"}, {Header: "GPUS (DESIRED)", Right: true}}
	rows := make([][]ui.Cell, 0, len(clusters))
	for _, cluster := range clusters {
		status := optional(cluster.Phase)
		switch {
		case cluster.Terminating:
			status = "Terminating"
		case cluster.Scaling:
			status = "Scaling"
		case cluster.Ready:
			status = "Ready"
		}
		workers := fmt.Sprintf("-/%d", cluster.DesiredWorkerNodes)
		if counts, err := cluster.Workers.Get(); err == nil {
			workers = fmt.Sprintf("%d/%d", counts.Ready, counts.Desired)
		}
		rows = append(rows, []ui.Cell{{Text: display(cluster.Name), Tone: ui.Strong}, {Text: optional(cluster.DisplayName)},
			{Text: status}, {Text: workers}, {Text: strconv.Itoa(cluster.DesiredGPUCount)}})
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), table(cmd, cols, rows))
	return err
}

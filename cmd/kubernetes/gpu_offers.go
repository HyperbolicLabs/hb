package kubernetes

import (
	"fmt"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const gpuOffersShortDesc = "List available Kubernetes GPU offers"
const gpuOffersLongDesc = `List GPU configurations for Kubernetes clusters with prices and availability.
Use GPU TYPE, GPUS/NODE and REGION when creating a cluster. Prices are in USD per GPU-hour.`

type gpuOffersCommander struct{ api command.API }

// NewGPUOffersCmd creates the cluster GPU discovery command.
func NewGPUOffersCmd() *naja.Command { return newGPUOffersCmd(&gpuOffersCommander{}) }

func newGPUOffersCmd(c *gpuOffersCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "gpu-offers",
		Short: gpuOffersShortDesc,
		Long:  gpuOffersLongDesc,
		RunE:  func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	configureFlags(cmd, &c.api, c.prepare, nil)
	return cmd
}

func (c *gpuOffersCommander) prepare(cmd *naja.Command) error { return prepareRead(cmd, &c.api) }

func (c *gpuOffersCommander) run(cmd *naja.Command) error {
	offers, err := c.api.Client.Kubernetes.GPUOffers(cmd.Context())
	if err != nil {
		return command.APIError("list Kubernetes GPU offers", err)
	}
	if c.api.JSON() {
		return command.WriteJSON(cmd, offers)
	}
	if len(offers) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No Kubernetes GPU offers found.")
		return err
	}
	cols := []ui.Column{{Header: "GPU TYPE"}, {Header: "REGION"}, {Header: "GPUS/NODE", Right: true}, {Header: "NODES AVAILABLE", Right: true}, {Header: "USD/GPU-HOUR", Right: true}}
	rows := make([][]ui.Cell, 0, len(offers))
	for _, offer := range offers {
		capacity := "-"
		if maxNodes, err := offer.MaxNodes.Get(); err == nil {
			capacity = fmt.Sprint(maxNodes)
		}
		rows = append(rows, []ui.Cell{{Text: display(offer.CanonicalGPUType), Tone: ui.Strong}, {Text: display(offer.Region)},
			{Text: fmt.Sprint(offer.GpusPerNode)}, {Text: capacity}, {Text: fmt.Sprintf("%g", offer.PricePerGPUHour)}})
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), table(cmd, cols, rows))
	return err
}

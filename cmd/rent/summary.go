package rent

import (
	"fmt"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const summaryShort = "Show active rental count and hourly cost"
const summaryLong = "Show how many rentals are active and their combined hourly cost, by rental term."

type summaryCommander struct{ command.API }

// NewSummaryCmd creates the active rental summary command.
func NewSummaryCmd() *naja.Command { return newSummaryCmd(&summaryCommander{}) }

func newSummaryCmd(c *summaryCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "summary", Short: summaryShort, Long: summaryLong, Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error { return c.prepare(cmd) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddFlags(cmd)
	return cmd
}

func (c *summaryCommander) prepare(cmd *naja.Command) error { return c.Prepare(cmd) }

func (c *summaryCommander) run(cmd *naja.Command) error {
	s, err := c.Client.Rentals.ActiveSummary(cmd.Context())
	if err != nil {
		return command.APIError("get active rental summary", err)
	}
	if c.JSON() {
		return command.WriteJSON(cmd, s)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Active rentals: %d (%s/hour)\nOn-demand: %d (%s/hour)\nReserved: %d (%s/hour)\nPrivate cloud: %d (%s/hour)\n",
		s.Count, usd(float64(s.CostPerHourCents)), s.ByTermType.OnDemand.Count, usd(float64(s.ByTermType.OnDemand.CostPerHourCents)),
		s.ByTermType.Reserved.Count, usd(float64(s.ByTermType.Reserved.CostPerHourCents)),
		s.ByTermType.PrivateCloud.Count, usd(float64(s.ByTermType.PrivateCloud.CostPerHourCents)))
	return err
}

func usd(cents float64) string { return fmt.Sprintf("$%.2f USD", cents/100) }

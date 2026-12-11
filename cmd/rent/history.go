package rent

import (
	"fmt"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const historyShort = "List past GPU rentals"
const historyLong = "List past GPU rentals, most recently terminated first. Labels match exactly."

type historyCommander struct {
	command.API
	listing listingFlags
}

// NewHistoryCmd creates the rental history command.
func NewHistoryCmd() *naja.Command { return newHistoryCmd(&historyCommander{}) }

func newHistoryCmd(c *historyCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "history", Short: historyShort, Long: historyLong, Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error { return c.prepare(cmd) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddFlags(cmd)
	c.listing.addFlags(cmd)
	return cmd
}

func (c *historyCommander) prepare(cmd *naja.Command) error {
	if err := c.listing.validate(cmd); err != nil {
		return err
	}
	return c.Prepare(cmd)
}

func (c *historyCommander) run(cmd *naja.Command) error {
	items, err := collectRentals(c.Client.Rentals.ListHistoryAll(cmd.Context(), hyperbolic.ListRentalHistoryParams{}),
		c.listing, cmd.Flags().Changed("label"), func(r hyperbolic.HistoricalRental) (string, error) { return r.Label.Get() })
	if err != nil {
		return command.APIError("list rental history", err)
	}
	if c.JSON() {
		return command.WriteJSON(cmd, items)
	}
	if len(items) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No matching past rentals.")
		return err
	}
	w := rentalTable(cmd, "TERMINATED (UTC)")
	for _, r := range items {
		writeRentalRow(w, r.RentalID, r.Label.GetOrEmpty(), r.GPUCount, r.GPUType, r.Region, r.TerminatedAt.UTC().Format(time.RFC3339))
	}
	return w.Flush()
}

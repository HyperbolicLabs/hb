package rent

import (
	"errors"
	"fmt"
	"iter"
	"text/tabwriter"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const listShort = "List active GPU rentals"
const listLong = "List active GPU rentals, most recently started first. Labels match exactly."

type listCommander struct {
	command.API
	listing listingFlags
}

// NewListCmd creates the active rental listing command.
func NewListCmd() *naja.Command { return newListCmd(&listCommander{}) }

func newListCmd(c *listCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "list", Short: listShort, Long: listLong, Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error { return c.prepare(cmd) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddFlags(cmd)
	c.listing.addFlags(cmd)
	return cmd
}

func (c *listCommander) prepare(cmd *naja.Command) error {
	if err := c.listing.validate(cmd); err != nil {
		return err
	}
	return c.Prepare(cmd)
}

func (c *listCommander) run(cmd *naja.Command) error {
	items, err := collectRentals(c.Client.Rentals.ListActiveAll(cmd.Context(), hyperbolic.ListActiveRentalsParams{}),
		c.listing, cmd.Flags().Changed("label"), func(r hyperbolic.RentalWithStatus) (string, error) { return r.Label.Get() })
	if err != nil {
		return command.APIError("list active rentals", err)
	}
	if c.JSON() {
		return command.WriteJSON(cmd, items)
	}
	if len(items) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No matching active rentals.")
		return err
	}
	w := rentalTable(cmd, "STATUS")
	for _, r := range items {
		writeRentalRow(w, r.RentalID, r.Label.GetOrEmpty(), r.GPUCount, r.GPUType, r.Region, string(r.Status))
	}
	return w.Flush()
}

type listingFlags struct {
	label string
	limit int
	all   bool
}

func (f *listingFlags) addFlags(cmd *naja.Command) {
	cmd.Flags().NewVar(&f.label, "label", "", "only rentals with this exact label")
	cmd.Flags().NewVar(&f.limit, "limit", 25, "maximum number of matching rentals to show")
	cmd.Flags().NewVar(&f.all, "all", false, "show all matching rentals")
}

func (f listingFlags) validate(cmd *naja.Command) error {
	if f.all && cmd.Flags().Changed("limit") {
		return errors.New("--all and --limit cannot be combined")
	}
	if f.limit < 1 {
		return errors.New("--limit must be positive")
	}
	return nil
}

func collectRentals[T any](seq iter.Seq2[T, error], f listingFlags, matchLabel bool, label func(T) (string, error)) ([]T, error) {
	items := make([]T, 0)
	for r, err := range seq {
		if err != nil {
			return nil, err
		}
		if matchLabel {
			value, err := label(r)
			if err != nil || value != f.label {
				continue
			}
		}
		items = append(items, r)
		if !f.all && len(items) == f.limit {
			break
		}
	}
	return items, nil
}

func rentalTable(cmd *naja.Command, lastColumn string) *tabwriter.Writer {
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintf(w, "RENTAL ID\tLABEL\tGPU\tREGION\t%s\n", lastColumn)
	return w
}

func writeRentalRow(w *tabwriter.Writer, id, label string, count int, gpu, region, lastCell string) {
	_, _ = fmt.Fprintf(w, "%s\t%s\t%dx %s\t%s\t%s\n", terminalText(id), terminalText(label), count,
		terminalText(gpu), terminalText(region), terminalText(lastCell))
}

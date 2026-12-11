package rent

import (
	"errors"
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const updateShort = "Change a rental label"
const updateLong = "Set a label on the specified rental. Pass an explicit empty label to clear it."

type updateCommander struct {
	rentalTarget
	label string
}

// NewUpdateCmd creates the rental label update command.
func NewUpdateCmd() *naja.Command { return newUpdateCmd(&updateCommander{}) }

func newUpdateCmd(c *updateCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "update RENTAL_ID", Short: updateShort, Long: updateLong, Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error { return c.prepare(cmd, args[0]) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddFlags(cmd)
	cmd.Flags().NewVar(&c.label, "label", "", "new label (required; empty clears the label)")
	return cmd
}

func (c *updateCommander) prepare(cmd *naja.Command, id string) error {
	if !cmd.Flags().Changed("label") {
		return errors.New("--label is required")
	}
	if err := validateLabel(c.label, true); err != nil {
		return err
	}
	return c.rentalTarget.prepare(cmd, id)
}

func (c *updateCommander) run(cmd *naja.Command) error {
	r, err := c.Client.Rentals.Update(cmd.Context(), hyperbolic.UpdateRentalParams{RentalID: c.id, Label: &c.label})
	if err == nil {
		err = checkAcknowledgement(c.id, r.RentalID)
	}
	if err != nil {
		return command.MutationError("update rental label", err, showReconciliation(c.id))
	}
	if c.JSON() {
		return command.WriteJSON(cmd, r)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Rental %s label updated to %q.\n", terminalText(c.id), r.Label.GetOrEmpty())
	return err
}

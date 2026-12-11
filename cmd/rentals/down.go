package rentals

import (
	"context"
	"errors"
	"fmt"

	"charm.land/huh/v2"
	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const downShortDesc = "Terminate a rental"

const downLongDesc = `Terminate a rental. This cannot be undone: the machine and its local disk
are gone, and billing stops.

hb asks before terminating. Pass --yes to skip the question, which is
required when there is no terminal to ask on.`

type downCommander struct {
	session session
	yes     bool
	json    bool
	// confirm asks the question. A field so tests can answer it.
	confirm func(title string) (bool, error)
}

func newDownCmd(cmder *downCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "down <rental-id>",
		Short: downShortDesc,
		Long:  downLongDesc,
		Example: `  hb rentals down <rental-id>
  hb rentals down <rental-id> --yes`,
		Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args[0])
		},
	}
	cmder.session.addFlags(cmd)
	cmd.Flags().NewVar(&cmder.yes, "yes", false, "terminate without asking")
	cmd.Flags().NewVar(&cmder.json, "json", false, "print the API's response as JSON")
	return cmd
}

func (c *downCommander) prepare(cmd *naja.Command) error {
	if !c.yes && c.confirm == nil {
		if !ui.IsTerminal(cmd.InOrStdin()) {
			return errors.New("there is no terminal to confirm on; pass --yes to terminate")
		}
		c.confirm = ask
	}
	if err := c.session.prepare(cmd); err != nil {
		return err
	}
	c.session.styled = !c.json && ui.Styled(cmd.ErrOrStderr())
	return nil
}

func (c *downCommander) run(cmd *naja.Command, id string) error {
	ctx := cmd.Context()
	r, err := c.session.get(ctx, id)
	if errors.Is(err, rental.ErrEnded) {
		return fmt.Errorf("rental %s has already ended", id)
	}
	if err != nil {
		return err
	}
	if !c.yes {
		ok, err := c.confirm(fmt.Sprintf("Terminate rental %s (%s)?", id, describe(r)))
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("cancelled; nothing was terminated")
		}
	}

	var result *hyperbolic.RentalTermination
	err = c.session.call(ctx, "Terminating "+id, func(ctx context.Context) (err error) {
		result, err = c.session.client.Rentals.Terminate(ctx, hyperbolic.TerminateRentalParams{RentalID: id})
		return err
	})
	if err != nil {
		return fmt.Errorf("could not terminate rental %s: %w", id, err)
	}
	if c.json {
		return printJSON(cmd.OutOrStdout(), result)
	}
	c.session.say(cmd.OutOrStdout(), ui.Good, fmt.Sprintf("Terminating rental %s.", em(id)))
	return nil
}

// describe names what a rental is, so the question says what will be lost.
func describe(r hyperbolic.RentalWithStatus) string {
	text := fmt.Sprintf("%dx %s in %s", r.GPUCount, r.GPUType, r.Region)
	if label := r.Label.GetOrEmpty(); label != "" {
		text += ", labelled " + label
	}
	if t, err := rental.CurrentTerm(r.CurrentTerm); err == nil && t.Type != "" {
		text += fmt.Sprintf(", %s/hr %s", dollars(t.CostPerHourCents), t.Type)
	}
	return text
}

func ask(title string) (bool, error) {
	var ok bool
	err := huh.NewConfirm().Title(title).Affirmative("Terminate").Negative("Keep it").Value(&ok).Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return false, nil
	}
	return ok, err
}

package rentals

import (
	"context"
	"fmt"
	"strconv"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const lsShortDesc = "List your active rentals"

const lsLongDesc = `List your active rentals, with their status, price and SSH endpoint.

The ID column is what the other rentals commands take.`

type lsCommander struct {
	session session
	json    bool
}

func newLsCmd(cmder *lsCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "ls",
		Short: lsShortDesc,
		Long:  lsLongDesc,
		Example: `  hb rentals ls
  hb rentals ls --json`,
		Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.session.addFlags(cmd)
	cmd.Flags().NewVar(&cmder.json, "json", false, "print the rentals as JSON")
	return cmd
}

func (c *lsCommander) prepare(cmd *naja.Command) error {
	if err := c.session.prepare(cmd); err != nil {
		return err
	}
	c.session.styled = !c.json && ui.Styled(cmd.OutOrStdout())
	return nil
}

func (c *lsCommander) run(cmd *naja.Command) error {
	var rentals []hyperbolic.RentalWithStatus
	err := c.session.call(cmd.Context(), "Loading rentals", func(ctx context.Context) (err error) {
		rentals, err = rental.Active(ctx, c.session.client)
		return err
	})
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if c.json {
		return printJSON(out, rentals)
	}
	if len(rentals) == 0 {
		c.session.say(out, ui.Muted, "No active rentals. Rent one with "+em("hb rentals up --gpu h100")+".")
		return nil
	}
	table := rentalsTable(rentals, c.session.styled)
	if !c.session.styled {
		return println(out, table)
	}
	return println(out, table+"\n\n"+ui.Paint("Connect with ", ui.Muted)+em("hb rentals ssh <id>")+ui.Paint(", or end one with ", ui.Muted)+em("hb rentals down <id>")+ui.Paint(".", ui.Muted))
}

func rentalsTable(rentals []hyperbolic.RentalWithStatus, styled bool) string {
	columns := []ui.Column{
		{Header: "ID"}, {Header: "LABEL"}, {Header: "GPUS"}, {Header: "STATUS"},
		{Header: "TERM"}, {Header: "$/HR", Right: true}, {Header: "REGION"}, {Header: "SSH"},
	}
	rows := make([][]ui.Cell, 0, len(rentals))
	for _, r := range rentals {
		term, price := ui.NotApplicable, ui.NotApplicable
		if t, err := rental.CurrentTerm(r.CurrentTerm); err == nil && t.Type != "" {
			term, price = ui.Cell{Text: t.Type}, ui.Cell{Text: dollars(t.CostPerHourCents)}
		}
		label := ui.NotApplicable
		if l := r.Label.GetOrEmpty(); l != "" {
			label = ui.Cell{Text: l}
		}
		rows = append(rows, []ui.Cell{
			{Text: r.RentalID, Tone: ui.Strong},
			label,
			{Text: fmt.Sprintf("%dx %s", r.GPUCount, r.GPUType)},
			statusCell(r),
			term,
			price,
			{Text: r.Region},
			sshCell(r.SSHEndpoints),
		})
	}
	return ui.Table(columns, rows, styled)
}

func statusCell(r hyperbolic.RentalWithStatus) ui.Cell {
	// A zero time is no interruption: some responses send one in place of null.
	if at, err := r.SpotInterruptAt.Get(); err == nil && !at.IsZero() {
		return ui.Cell{Text: fmt.Sprintf("%s, interrupted at %s", r.Status, at.UTC().Format(time.Kitchen+" UTC")), Tone: ui.Warn}
	}
	switch r.Status {
	case hyperbolic.RentalStatusRunning:
		return ui.Cell{Text: string(r.Status), Tone: ui.Good}
	case hyperbolic.RentalStatusPending, hyperbolic.RentalStatusRebooting:
		return ui.Cell{Text: string(r.Status), Tone: ui.Warn}
	case hyperbolic.RentalStatusFailed, hyperbolic.RentalStatusTerminating, hyperbolic.RentalStatusTerminated:
		return ui.Cell{Text: string(r.Status), Tone: ui.Bad}
	default:
		return ui.Cell{Text: string(r.Status), Tone: ui.Muted}
	}
}

func sshCell(endpoints []hyperbolic.SSHEndpoint) ui.Cell {
	if len(endpoints) == 0 {
		return ui.NotApplicable
	}
	first := endpoints[0]
	text := first.User + "@" + first.Host
	if first.Port != 22 {
		text += ":" + strconv.Itoa(first.Port)
	}
	if more := len(endpoints) - 1; more > 0 {
		text += fmt.Sprintf(" (+%d)", more)
	}
	return ui.Cell{Text: text}
}

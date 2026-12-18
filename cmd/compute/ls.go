package compute

import (
	"context"
	"fmt"
	"strconv"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const lsShortDesc = "List active machines"

const lsLongDesc = `List active machines, including pending machines and scheduled spot
interruptions. Use --spot to list only active spot machines. For ended
machines, run hb compute history. Storage volumes are billed separately.`

type lsCommander struct {
	session  session
	output   command.Output
	spotFlag bool
	term     *hyperbolic.TermType
}

// NewLsCmd creates the machine ls command.
func NewLsCmd() *naja.Command { return newLsCmd(&lsCommander{}) }

func newLsCmd(cmder *lsCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   lsShortDesc,
		Long:    lsLongDesc,
		Example: `  hb compute ls
  hb compute ls --spot --json`,
		Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.session.addFlags(cmd)
	cmder.output.AddFlags(cmd)
	cmd.Flags().NewVar(&cmder.spotFlag, "spot", false, "list only active spot machines")
	return cmd
}

func (c *lsCommander) prepare(cmd *naja.Command) error {
	c.term = nil
	if c.spotFlag {
		c.term = hyperbolic.Ptr(hyperbolic.TermTypeSpot)
	}
	c.spotFlag = false
	cmd.Flags().Lookup("spot").Changed = false
	if err := c.output.Prepare(cmd); err != nil {
		return err
	}
	if err := c.session.prepare(cmd); err != nil {
		return err
	}
	c.session.styled = !c.output.JSON() && ui.Styled(cmd.OutOrStdout())
	return nil
}

func (c *lsCommander) run(cmd *naja.Command) error {
	var active []hyperbolic.RentalWithStatus
	if err := c.session.call(cmd.Context(), "Loading machines", func(ctx context.Context) (err error) {
		active, err = rental.Active(ctx, c.session.client, c.term)
		return err
	}); err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if c.output.JSON() {
		return command.WriteJSON(cmd, active)
	}
	if len(active) == 0 {
		if c.term != nil {
			c.session.say(cmd.ErrOrStderr(), ui.Muted, "See ended spot machines: hb compute history --spot")
			return printLine(out, "No active spot machines.")
		}
		c.session.say(cmd.ErrOrStderr(), ui.Muted, "Browse GPUs with "+emphasize("hb compute discover")+". See ended machines: hb compute history")
		return printLine(out, "No active machines.")
	}
	if c.session.styled {
		c.session.say(cmd.ErrOrStderr(), ui.Muted, "Inspect a machine with "+emphasize("hb compute show ID")+".")
	}
	return printLine(out, machinesTable(active, c.session.styled))
}

func machinesTable(machines []hyperbolic.RentalWithStatus, styled bool) string {
	columns := []ui.Column{
		{Header: "ID"}, {Header: "LABEL"}, {Header: "GPUS"}, {Header: "STATUS"},
		{Header: "TERM"}, {Header: "$/HR", Right: true}, {Header: "REGION"}, {Header: "SSH"},
	}
	rows := make([][]ui.Cell, 0, len(machines))
	for _, r := range machines {
		term, price := rentalTermCells(r.CurrentTerm)
		label := ui.NotApplicable
		if text := r.Label.GetOrEmpty(); text != "" {
			label = ui.Cell{Text: text}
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
		return ui.Cell{Text: fmt.Sprintf("%s, spot interruption scheduled for %s", r.Status, at.UTC().Format(time.RFC3339)), Tone: ui.Warn}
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

func rentalTermCells(term hyperbolic.RentalTerm) (name, price ui.Cell) {
	name, price = ui.NotApplicable, ui.NotApplicable
	if t, err := rental.CurrentTerm(term); err == nil {
		if t.Type != "" {
			name = ui.Cell{Text: t.Type}
		}
		if t.HasHourlyRate {
			price = ui.Cell{Text: dollars(t.CostPerHourCents)}
		}
	}
	return name, price
}

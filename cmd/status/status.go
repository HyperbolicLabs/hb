package status

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/rentalcmd"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const statusShortDesc = "List active rentals or inspect one"

const statusLongDesc = `List active rentals, including pending rentals and scheduled spot
interruptions. Pass a rental ID to show details for an active or ended
rental. Storage volumes are billed separately.`

type statusCommander struct {
	session rentalcmd.Session
	output  command.Output
}

// NewStatusCmd creates the status command.
func NewStatusCmd() *naja.Command { return newStatusCmd(&statusCommander{}) }

func newStatusCmd(cmder *statusCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "status [ID]",
		Short: statusShortDesc,
		Long:  statusLongDesc,
		Example: `  hb status
  hb status r_7kd2 --json`,
		Args:              naja.MaximumNArgs(1),
		ValidArgsFunction: rentalcmd.CompleteID,
		PreRunE: func(cmd *naja.Command, args []string) error {
			return cmder.prepare(cmd, args)
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args)
		},
	}
	cmder.session.AddFlags(cmd)
	cmder.output.AddFlags(cmd)
	return cmd
}

func (c *statusCommander) prepare(cmd *naja.Command, args []string) error {
	if len(args) == 1 {
		if err := rental.ValidateID(args[0]); err != nil {
			return err
		}
	}
	if err := c.output.Prepare(cmd); err != nil {
		return err
	}
	if err := c.session.Prepare(cmd); err != nil {
		return err
	}
	c.session.Styled = !c.output.JSON() && ui.Styled(cmd.OutOrStdout())
	return nil
}

func (c *statusCommander) run(cmd *naja.Command, args []string) error {
	if len(args) == 0 {
		return c.list(cmd)
	}
	return c.inspect(cmd, args[0])
}

func (c *statusCommander) list(cmd *naja.Command) error {
	var active []hyperbolic.RentalWithStatus
	if err := c.session.Call(cmd.Context(), "Loading rentals", func(ctx context.Context) (err error) {
		active, err = rental.Active(ctx, c.session.Client)
		return err
	}); err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if c.output.JSON() {
		return command.WriteJSON(cmd, active)
	}
	if len(active) == 0 {
		c.session.Say(cmd.ErrOrStderr(), ui.Muted, "Browse GPUs with "+rentalcmd.Emphasize("hb gpus")+".")
		return rentalcmd.PrintLine(out, "No active rentals.")
	}
	if c.session.Styled {
		c.session.Say(cmd.ErrOrStderr(), ui.Muted, "Inspect a rental with "+rentalcmd.Emphasize("hb status ID")+".")
	}
	return rentalcmd.PrintLine(out, rentalsTable(active, c.session.Styled))
}

func (c *statusCommander) inspect(cmd *naja.Command, id string) error {
	var lookup *hyperbolic.RentalLookup
	if err := c.session.Call(cmd.Context(), "Looking up "+id, func(ctx context.Context) (err error) {
		lookup, err = rental.Lookup(ctx, c.session.Client, id)
		return err
	}); err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if c.output.JSON() {
		return command.WriteJSON(cmd, lookup)
	}
	state, err := lookup.Discriminator()
	if err != nil {
		return fmt.Errorf("rental %q: %w", id, err)
	}
	var text, next string
	switch state {
	case string(hyperbolic.ActiveRentalLookupStateActive):
		active, err := lookup.AsActiveRentalLookup()
		if err != nil {
			return fmt.Errorf("rental %q: %w", id, err)
		}
		text, next = activeRentalStatus(active.Rental, id)
	case string(hyperbolic.TerminatedRentalLookupStateTerminated):
		ended, err := lookup.AsTerminatedRentalLookup()
		if err != nil {
			return fmt.Errorf("rental %q: %w", id, err)
		}
		text = endedRentalStatus(ended.Rental, id)
		next = "See active rentals: hb status"
	default:
		return fmt.Errorf("rental %q: API sent a lookup state this CLI does not understand: %q", id, state)
	}
	if err := rentalcmd.PrintLine(out, text); err != nil {
		return err
	}
	c.session.Say(cmd.ErrOrStderr(), ui.Muted, next)
	return nil
}

func activeRentalStatus(r hyperbolic.RentalWithStatus, id string) (text, next string) {
	var detail strings.Builder
	term, price := rentalTermCells(r.CurrentTerm)
	rate := price.Text
	if price != ui.NotApplicable {
		rate += "/hr"
	}
	fmt.Fprintf(&detail, "ID: %s\nLabel: %s\nGPUs: %dx %s\nRegion: %s\nState: %s\nTerm: %s\nRate: %s",
		id, statusLabel(r.Label.GetOrEmpty()), r.GPUCount, r.GPUType, r.Region, r.Status, term.Text, rate)
	if at, err := r.SpotInterruptAt.Get(); err == nil && !at.IsZero() {
		fmt.Fprintf(&detail, "\nSpot interruption scheduled: %s", at.UTC().Format(time.RFC3339))
	}
	if n := max(len(r.Nodes), len(r.SSHEndpoints)); n > 0 {
		fmt.Fprintf(&detail, "\nNodes: %d", n)
		for i, node := range r.Nodes {
			fmt.Fprintf(&detail, "\n  Node %d: %d GPU(s), %d GB RAM, %d GB storage", i, node.GPUCount, node.RAMGb, node.StorageGb)
		}
	} else {
		detail.WriteString("\nNodes: not reported")
	}
	if len(r.SSHEndpoints) == 0 {
		detail.WriteString("\nSSH endpoints: none reported")
	} else {
		detail.WriteString("\nSSH endpoints:")
		for i, endpoint := range r.SSHEndpoints {
			fmt.Fprintf(&detail, "\n  Node %d: %s@%s", i, endpoint.User, net.JoinHostPort(endpoint.Host, strconv.Itoa(endpoint.Port)))
		}
	}

	quotedID := sshcmd.Quote([]string{id})
	end := "End rental: hb terminate " + quotedID
	switch r.Status {
	case hyperbolic.RentalStatusFailed, hyperbolic.RentalStatusTerminating, hyperbolic.RentalStatusTerminated:
		next = "See active rentals: hb status"
	case hyperbolic.RentalStatusRunning:
		if len(r.SSHEndpoints) > 0 {
			next = "Connect: hb ssh " + quotedID + "    " + end
			break
		}
		fallthrough
	default:
		next = "Wait for SSH: hb wait " + quotedID + "    " + end
	}
	return detail.String(), next
}

func endedRentalStatus(r hyperbolic.HistoricalRental, id string) string {
	// The SDK doesn't document the units of TotalCost. Keep it in raw JSON only.
	var detail strings.Builder
	state := string(r.Status)
	if state == "" {
		state = string(hyperbolic.RentalStatusTerminated)
	}
	term, _ := rentalTermCells(r.CurrentTerm)
	fmt.Fprintf(&detail, "ID: %s\nLabel: %s\nGPUs: %dx %s\nRegion: %s\nState: %s (ended)\nTerm: %s",
		id, statusLabel(r.Label.GetOrEmpty()), r.GPUCount, r.GPUType, r.Region, state, term.Text)
	if !r.TerminatedAt.IsZero() {
		fmt.Fprintf(&detail, "\nEnded at: %s", r.TerminatedAt.UTC().Format(time.RFC3339))
	}
	if reason := r.TerminationReason.GetOrEmpty(); reason != "" {
		fmt.Fprintf(&detail, "\nReason: %s", reason)
	}
	return detail.String()
}

func statusLabel(label string) string {
	if label == "" {
		return ui.NotApplicable.Text
	}
	return label
}

func rentalTermCells(term hyperbolic.RentalTerm) (name, price ui.Cell) {
	name, price = ui.NotApplicable, ui.NotApplicable
	if t, err := rental.CurrentTerm(term); err == nil {
		if t.Type != "" {
			name = ui.Cell{Text: t.Type}
		}
		if t.HasHourlyRate {
			price = ui.Cell{Text: rentalcmd.Dollars(t.CostPerHourCents)}
		}
	}
	return name, price
}

func rentalsTable(rentals []hyperbolic.RentalWithStatus, styled bool) string {
	columns := []ui.Column{
		{Header: "ID"}, {Header: "LABEL"}, {Header: "GPUS"}, {Header: "STATUS"},
		{Header: "TERM"}, {Header: "$/HR", Right: true}, {Header: "REGION"}, {Header: "SSH"},
	}
	rows := make([][]ui.Cell, 0, len(rentals))
	for _, r := range rentals {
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

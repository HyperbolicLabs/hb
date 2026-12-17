package compute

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
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const showShortDesc = "Show details for a machine"

const showLongDesc = `Show details for an active or ended machine by ID, including spot
interruption details when reported. Storage volumes are billed separately.`

type showCommander struct {
	session session
	output  command.Output
}

// NewShowCmd creates the machine show command.
func NewShowCmd() *naja.Command { return newShowCmd(&showCommander{}) }

func newShowCmd(cmder *showCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "show ID",
		Short: showShortDesc,
		Long:  showLongDesc,
		Example: `  hb compute show r_7kd2
  hb compute show r_7kd2 --json`,
		Args:              naja.ExactArgs(1),
		ValidArgsFunction: completeMachineID,
		PreRunE: func(cmd *naja.Command, args []string) error {
			return cmder.prepare(cmd, args[0])
		},
		RunE: func(cmd *naja.Command, args []string) error {
			return cmder.run(cmd, args[0])
		},
	}
	cmder.session.addFlags(cmd)
	cmder.output.AddFlags(cmd)
	return cmd
}

func (c *showCommander) prepare(cmd *naja.Command, id string) error {
	if err := rental.ValidateID(id); err != nil {
		return err
	}
	if err := c.output.Prepare(cmd); err != nil {
		return err
	}
	if err := c.session.prepare(cmd); err != nil {
		return err
	}
	c.session.styled = !c.output.JSON() && ui.Styled(cmd.OutOrStdout())
	return nil
}

func (c *showCommander) run(cmd *naja.Command, id string) error {
	var lookup *hyperbolic.RentalLookup
	if err := c.session.call(cmd.Context(), "Looking up "+id, func(ctx context.Context) (err error) {
		lookup, err = rental.Lookup(ctx, c.session.client, id)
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
		return fmt.Errorf("machine %q: %w", id, err)
	}
	var text, next string
	switch state {
	case string(hyperbolic.ActiveRentalLookupStateActive):
		active, err := lookup.AsActiveRentalLookup()
		if err != nil {
			return fmt.Errorf("machine %q: %w", id, err)
		}
		text, next = activeMachineDetails(active.Rental, id)
	case string(hyperbolic.TerminatedRentalLookupStateTerminated):
		ended, err := lookup.AsTerminatedRentalLookup()
		if err != nil {
			return fmt.Errorf("machine %q: %w", id, err)
		}
		text = endedMachineDetails(ended.Rental, id)
		next = "See ended machines: hb compute history    See active machines: hb compute ls"
	default:
		return fmt.Errorf("machine %q: API sent a lookup state this CLI does not understand: %q", id, state)
	}
	if err := printLine(out, text); err != nil {
		return err
	}
	c.session.say(cmd.ErrOrStderr(), ui.Muted, next)
	return nil
}

func activeMachineDetails(r hyperbolic.RentalWithStatus, id string) (text, next string) {
	var detail strings.Builder
	term, price := rentalTermCells(r.CurrentTerm)
	rate := price.Text
	if price != ui.NotApplicable {
		rate += "/hr"
	}
	fmt.Fprintf(&detail, "ID: %s\nLabel: %s\nGPUs: %dx %s\nRegion: %s\nState: %s\nTerm: %s\nRate: %s",
		id, machineLabel(r.Label.GetOrEmpty()), r.GPUCount, r.GPUType, r.Region, r.Status, term.Text, rate)
	if at, err := r.SpotInterruptAt.Get(); err == nil && !at.IsZero() {
		fmt.Fprintf(&detail, "\nSpot interruption scheduled: %s", at.UTC().Format(time.RFC3339))
	}
	if notice, err := r.SpotNoticeSeconds.Get(); err == nil && notice >= 0 {
		fmt.Fprintf(&detail, "\nSpot notice promised: %s", time.Duration(notice)*time.Second)
	}
	if r.EthernetVariant.GetOrEmpty() == hyperbolic.EthernetVariantShared {
		detail.WriteString("\nNetwork: ethernet (shared)")
	}
	if n := max(len(r.Nodes), len(r.SSHEndpoints)); n > 0 {
		fmt.Fprintf(&detail, "\nNodes: %d", n)
		for i, node := range r.Nodes {
			fmt.Fprintf(&detail, "\n  Node %d: %d GPU(s), %d GB RAM, %d GB storage", i, node.GPUCount, node.RAMGb, node.StorageGb)
			if path := node.ScratchMountPath.GetOrEmpty(); path != "" {
				fmt.Fprintf(&detail, " (local scratch: %s)", path)
			}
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
			if hostname := endpoint.Hostname.GetOrEmpty(); hostname != "" {
				fmt.Fprintf(&detail, " (DNS: %s)", hostname)
			}
		}
	}

	quotedID := sshcmd.Quote([]string{id})
	end := "End machine: hb compute terminate " + quotedID
	switch r.Status {
	case hyperbolic.RentalStatusFailed, hyperbolic.RentalStatusTerminating, hyperbolic.RentalStatusTerminated:
		next = "See active machines: hb compute ls"
	case hyperbolic.RentalStatusRunning:
		if len(r.SSHEndpoints) > 0 {
			next = "Connect: hb compute ssh " + quotedID + "    " + end
			break
		}
		fallthrough
	default:
		next = "Wait for SSH: hb compute wait " + quotedID + "    " + end
	}
	return detail.String(), next
}

func endedMachineDetails(r hyperbolic.TerminatedRental, id string) string {
	// The SDK doesn't document the units of TotalCost. Keep it in raw JSON only.
	var detail strings.Builder
	state := string(r.Status)
	if state == "" {
		state = string(hyperbolic.RentalStatusTerminated)
	}
	term, _ := rentalTermCells(r.CurrentTerm)
	fmt.Fprintf(&detail, "ID: %s\nLabel: %s\nGPUs: %dx %s\nRegion: %s\nState: %s (ended)\nTerm: %s",
		id, machineLabel(r.Label.GetOrEmpty()), r.GPUCount, r.GPUType, r.Region, state, term.Text)
	if !r.TerminatedAt.IsZero() {
		fmt.Fprintf(&detail, "\nEnded at: %s", r.TerminatedAt.UTC().Format(time.RFC3339))
	}
	if reason := r.TerminationReason.GetOrEmpty(); reason != "" {
		fmt.Fprintf(&detail, "\nReason: %s", reason)
	}
	if interruption, err := r.SpotInterruption.Get(); err == nil {
		if at := interruption.InterruptAt; !at.IsZero() {
			fmt.Fprintf(&detail, "\nSpot interruption scheduled for: %s", at.UTC().Format(time.RFC3339))
		}
		if at := interruption.InterruptedAt.GetOrEmpty(); !at.IsZero() {
			fmt.Fprintf(&detail, "\nSpot interruption occurred at: %s", at.UTC().Format(time.RFC3339))
		}
	}
	return detail.String()
}

func machineLabel(label string) string {
	if label == "" {
		return ui.NotApplicable.Text
	}
	return label
}

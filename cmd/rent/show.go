package rent

import (
	"context"
	"fmt"
	"strings"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const showShort = "Show an active or past GPU rental"
const showLong = "Show a rental by its ID, including numbered SSH endpoints for active rentals."

type showCommander struct{ rentalTarget }

// NewShowCmd creates the single-rental lookup command.
func NewShowCmd() *naja.Command { return newShowCmd(&showCommander{}) }

func newShowCmd(c *showCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "show RENTAL_ID", Short: showShort, Long: showLong, Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error { return c.prepare(cmd, args[0]) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddFlags(cmd)
	return cmd
}

func (c *showCommander) prepare(cmd *naja.Command, id string) error {
	return c.rentalTarget.prepare(cmd, id)
}

func (c *showCommander) run(cmd *naja.Command) error {
	lookup, value, err := c.lookup(cmd.Context())
	if err != nil {
		return err
	}
	if c.JSON() {
		return command.WriteJSON(cmd, lookup)
	}
	var out strings.Builder
	switch v := value.(type) {
	case hyperbolic.ActiveRentalLookup:
		r := v.Rental
		writeRentalDetails(&out, r.RentalID, r.Label.GetOrEmpty(), string(r.Status), string(r.RentalType), r.GPUCount, r.GPUType, r.Region, r.CurrentTerm)
		if optOut, err := r.MonitoringOptOut.Get(); err == nil {
			collection := "on"
			if optOut {
				collection = "off"
			}
			_, _ = fmt.Fprintf(&out, "Telemetry collection: %s\n", collection)
		}
		for i, ep := range r.SSHEndpoints {
			_, _ = fmt.Fprintf(&out, "SSH endpoint %d: user %s, host %s, port %d\n", i+1, terminalText(ep.User), terminalText(ep.Host), ep.Port)
		}
		if r.Instances != nil {
			for _, instance := range *r.Instances {
				_, _ = fmt.Fprintf(&out, "Instance: %s (%s, supports reboot: %t)\n", terminalText(instance.InstanceRef), terminalText(instance.Phase), instance.SupportsReboot)
			}
		}
	case hyperbolic.TerminatedRentalLookup:
		r := v.Rental
		writeRentalDetails(&out, r.RentalID, r.Label.GetOrEmpty(), string(hyperbolic.RentalStatusTerminated), string(r.RentalType), r.GPUCount, r.GPUType, r.Region, r.CurrentTerm)
		_, _ = fmt.Fprintf(&out, "Terminated: %s\n", r.TerminatedAt.UTC().Format(time.RFC3339))
		if reason := r.TerminationReason.GetOrEmpty(); reason != "" {
			_, _ = fmt.Fprintf(&out, "Reason: %s\n", terminalText(reason))
		}
	}
	_, err = fmt.Fprint(cmd.OutOrStdout(), out.String())
	return err
}

func writeRentalDetails(out *strings.Builder, id, label, status, machine string, count int, gpu, region string, term hyperbolic.RentalTerm) {
	_, _ = fmt.Fprintf(out, "Rental ID: %s\nLabel: %q\nStatus: %s\nMachine: %s\nGPUs: %dx %s\nRegion: %s\n",
		terminalText(id), label, terminalText(status), terminalText(machine), count, terminalText(gpu), terminalText(region))
	if termType, err := term.Discriminator(); err == nil && termType != "" {
		_, _ = fmt.Fprintf(out, "Term: %s\n", terminalText(termType))
		if termType == string(hyperbolic.TermTypeReserved) {
			if reserved, err := term.AsReservedTerm(); err == nil && !reserved.ReservedUntil.GetOrEmpty().IsZero() {
				_, _ = fmt.Fprintf(out, "Reserved until: %s\n", reserved.ReservedUntil.GetOrEmpty().UTC().Format(time.RFC3339Nano))
			}
		}
	}
}

// rentalTarget is the connection and explicit ID shared by single-rental commands.
type rentalTarget struct {
	command.API
	id string
}

func (t *rentalTarget) prepare(cmd *naja.Command, id string) error {
	if err := validateTarget(id, "RENTAL_ID"); err != nil {
		return err
	}
	t.id = id
	return t.Prepare(cmd)
}

func (t *rentalTarget) lookup(ctx context.Context) (*hyperbolic.RentalLookup, any, error) {
	r, err := t.Client.Rentals.Get(ctx, hyperbolic.GetRentalParams{RentalID: t.id})
	if err != nil {
		return nil, nil, command.APIError("look up rental", err)
	}
	value, err := r.ValueByDiscriminator()
	if err != nil {
		return nil, nil, fmt.Errorf("read rental lookup: %w", err)
	}
	var id string
	switch v := value.(type) {
	case hyperbolic.ActiveRentalLookup:
		id = v.Rental.RentalID
	case hyperbolic.TerminatedRentalLookup:
		id = v.Rental.RentalID
	}
	if id != t.id {
		return nil, nil, fmt.Errorf("rental lookup returned ID %q, expected %q", id, t.id)
	}
	return r, value, nil
}

func (t *rentalTarget) active(ctx context.Context) (hyperbolic.RentalWithStatus, error) {
	_, value, err := t.lookup(ctx)
	if err != nil {
		return hyperbolic.RentalWithStatus{}, err
	}
	if v, ok := value.(hyperbolic.ActiveRentalLookup); ok {
		return v.Rental, nil
	}
	return hyperbolic.RentalWithStatus{}, fmt.Errorf("rental %q has already ended", t.id)
}

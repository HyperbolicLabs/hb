package rent

import (
	"errors"
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const monitoringShort = "Change Hyperbolic telemetry collection on a rental"
const monitoringLong = "Turn GPU and system telemetry collection on or off for a supported standalone VM."

type monitoringCommander struct {
	rentalTarget
	collection string
}

// NewMonitoringCmd creates the telemetry opt-in/opt-out command.
func NewMonitoringCmd() *naja.Command { return newMonitoringCmd(&monitoringCommander{}) }

func newMonitoringCmd(c *monitoringCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "monitoring RENTAL_ID", Short: monitoringShort, Long: monitoringLong, Args: naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error { return c.prepare(cmd, args[0]) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddFlags(cmd)
	cmd.Flags().NewVar(&c.collection, "collection", "", "telemetry collection (on or off; required)")
	return cmd
}

func (c *monitoringCommander) prepare(cmd *naja.Command, id string) error {
	if c.collection != "on" && c.collection != "off" {
		return errors.New("--collection must be on or off")
	}
	return c.rentalTarget.prepare(cmd, id)
}

func (c *monitoringCommander) run(cmd *naja.Command) error {
	ctx := cmd.Context()
	r, err := c.active(ctx)
	if err != nil {
		return err
	}
	_, managedErr := r.ManagedCluster.Get()
	_, privateErr := r.PrivateCluster.Get()
	_, settingErr := r.MonitoringOptOut.Get()
	if r.RentalType != hyperbolic.RentalTypeVirtualMachine || managedErr == nil || privateErr == nil || settingErr != nil ||
		(r.Status != hyperbolic.RentalStatusRunning && r.Status != hyperbolic.RentalStatusPending) {
		return errors.New("telemetry can only be changed for supported standalone running or pending VMs; the API did not confirm support for this rental")
	}
	result, err := c.Client.Rentals.SetMonitoringOptOut(ctx, hyperbolic.SetRentalMonitoringOptOutParams{RentalID: c.id, MonitoringOptOut: c.collection == "off"})
	if err != nil {
		return command.MutationError("change telemetry collection", err, showReconciliation(c.id))
	}
	if !result.Success {
		return errors.New("API did not acknowledge the telemetry change")
	}
	if c.JSON() {
		return command.WriteJSON(cmd, result)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Telemetry collection change to %s accepted for %s; it can take a few minutes.\n", c.collection, terminalText(c.id))
	return err
}

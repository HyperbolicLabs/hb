package sshkey

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

type machineKeyTarget struct {
	api       command.API
	id        int
	machineID string
}

func (t *machineKeyTarget) addFlags(cmd *naja.Command) {
	t.api.AddFlags(cmd)
	cmd.Flags().NewVar(&t.machineID, "machine", "", "target machine ID (required)")
}

func (t *machineKeyTarget) prepare(cmd *naja.Command, rawID string) error {
	if err := t.validate(rawID); err != nil {
		return err
	}
	return t.api.Prepare(cmd)
}

func (t *machineKeyTarget) validate(rawID string) error {
	id, err := parseKeyID(rawID)
	if err != nil {
		return err
	}
	t.id = id
	return validateMachineID(t.machineID)
}

func (t *machineKeyTarget) checkEligibility(cmd *naja.Command) error {
	lookup, err := t.api.Client.Rentals.Get(cmd.Context(), hyperbolic.GetRentalParams{RentalID: t.machineID})
	if err != nil {
		return command.APIError("get machine for SSH key change", err)
	}
	value, err := lookup.ValueByDiscriminator()
	if err != nil {
		return fmt.Errorf("read machine %q: %w", t.machineID, err)
	}
	active, ok := value.(hyperbolic.ActiveRentalLookup)
	if !ok || active.Rental.RentalType != hyperbolic.RentalTypeVirtualMachine ||
		(active.Rental.Status != hyperbolic.RentalStatusRunning && active.Rental.Status != hyperbolic.RentalStatusPending) {
		return fmt.Errorf("machine %q must be a running or pending virtual machine to change SSH keys", t.machineID)
	}
	if !active.Rental.SupportsSSHKeyUpdates {
		return fmt.Errorf("machine %q does not support SSH key updates", t.machineID)
	}
	return nil
}

func (t *machineKeyTarget) writeResult(cmd *naja.Command, result *hyperbolic.SuccessResponse, verb, message string) error {
	if !result.Success {
		return fmt.Errorf("API did not acknowledge the SSH key %s", verb)
	}
	if t.api.JSON() {
		return command.WriteJSON(cmd, struct {
			ID       int    `json:"id"`
			RentalID string `json:"rentalId"`
			Success  bool   `json:"success"`
		}{ID: t.id, RentalID: t.machineID, Success: result.Success})
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), message)
	return err
}

package sshkey

import (
	"fmt"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

type rentalKeyTarget struct {
	api      command.API
	id       int
	rentalID string
}

func (t *rentalKeyTarget) addFlags(cmd *naja.Command) {
	t.api.AddFlags(cmd)
	cmd.Flags().NewVar(&t.rentalID, "rental", "", "target rental ID (required)")
}

func (t *rentalKeyTarget) prepare(cmd *naja.Command, rawID string) error {
	id, err := parseKeyID(rawID)
	if err != nil {
		return err
	}
	t.id = id
	if err := validateRentalID(t.rentalID); err != nil {
		return err
	}
	return t.api.Prepare(cmd)
}

func (t *rentalKeyTarget) checkEligibility(cmd *naja.Command) error {
	lookup, err := t.api.Client.Rentals.Get(cmd.Context(), hyperbolic.GetRentalParams{RentalID: t.rentalID})
	if err != nil {
		return command.APIError("get rental for SSH key change", err)
	}
	value, err := lookup.ValueByDiscriminator()
	if err != nil {
		return fmt.Errorf("read rental %q: %w", t.rentalID, err)
	}
	active, ok := value.(hyperbolic.ActiveRentalLookup)
	if !ok || active.Rental.RentalType != hyperbolic.RentalTypeVirtualMachine ||
		(active.Rental.Status != hyperbolic.RentalStatusRunning && active.Rental.Status != hyperbolic.RentalStatusPending) {
		return fmt.Errorf("rental %q must be a running or pending virtual machine to change SSH keys", t.rentalID)
	}
	if !active.Rental.SupportsSSHKeyUpdates {
		return fmt.Errorf("rental %q does not support SSH key updates", t.rentalID)
	}
	return nil
}

func (t *rentalKeyTarget) writeResult(cmd *naja.Command, result *hyperbolic.SuccessResponse, verb, message string) error {
	if !result.Success {
		return fmt.Errorf("API did not acknowledge the SSH key %s", verb)
	}
	if t.api.JSON() {
		return command.WriteJSON(cmd, struct {
			ID       int    `json:"id"`
			RentalID string `json:"rentalId"`
			Success  bool   `json:"success"`
		}{ID: t.id, RentalID: t.rentalID, Success: result.Success})
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), message)
	return err
}

package rent

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
)

const createShort = "Create an on-demand GPU rental"
const createLong = `Create an on-demand VM or bare metal rental. Select an exact GPU model,
count and region from rent options. Bare metal requires a network and counts
in multiples of eight. The displayed hourly price is an estimate, not a cap.`

type createCommander struct {
	command.API
	gpu, region, machine, label, network string
	count, sshKey                        int
	yes                                  bool
}

// NewCreateCmd creates the on-demand rental provisioning command.
func NewCreateCmd() *naja.Command { return newCreateCmd(&createCommander{}) }

func newCreateCmd(c *createCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "create", Short: createShort, Long: createLong, Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error { return c.prepare(cmd) },
		RunE:    func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.AddFlags(cmd)
	command.AddYesFlag(cmd, &c.yes)
	f := cmd.Flags()
	f.NewVar(&c.gpu, "gpu", "", "exact GPU model (required)")
	f.NewVar(&c.count, "count", 0, "number of GPUs to rent (required)")
	f.NewVar(&c.region, "region", "", "exact region (required)")
	f.NewVar(&c.machine, "type", "vm", "machine type (vm or bare-metal)")
	f.NewVar(&c.network, "network", "", "bare metal network (ethernet or infiniband)")
	f.NewVar(&c.label, "label", "", "rental label (generated if omitted)")
	f.NewVar(&c.sshKey, "ssh-key", 0, "saved SSH public key ID (defaults to the most recently added key)")
	return cmd
}

func (c *createCommander) prepare(cmd *naja.Command) error {
	if err := validateTarget(c.gpu, "--gpu"); err != nil {
		return err
	}
	if err := validateTarget(c.region, "--region"); err != nil {
		return err
	}
	if c.count < 1 {
		return errors.New("--count must be positive")
	}
	switch c.machine {
	case "vm":
		if cmd.Flags().Changed("network") {
			return errors.New("--network is only for bare-metal rentals")
		}
	case "bare-metal":
		if !hyperbolic.CreateRentalParamsNetworkType(c.network).Valid() {
			return errors.New("bare metal requires --network ethernet or infiniband")
		}
		if c.count%8 != 0 {
			return errors.New("bare metal requires --count in multiples of eight")
		}
	default:
		return errors.New("--type must be vm or bare-metal")
	}
	if cmd.Flags().Changed("label") {
		if err := validateLabel(c.label, false); err != nil {
			return err
		}
	}
	if cmd.Flags().Changed("ssh-key") && c.sshKey <= 0 {
		return errors.New("--ssh-key must be a positive key ID")
	}
	if err := c.Prepare(cmd); err != nil {
		return err
	}
	return command.CheckConfirmation(cmd, c.JSON(), c.yes)
}

func (c *createCommander) run(cmd *naja.Command) error {
	ctx := cmd.Context()
	options, err := rentaloptions.List(ctx, c.Client)
	if err != nil {
		return command.APIError("check capacity for create", err)
	}
	machine := hyperbolic.RentalTypeVirtualMachine
	if c.machine == "bare-metal" {
		machine = hyperbolic.RentalTypeBareMetal
	}
	option, err := c.selectOption(options, machine)
	if err != nil {
		return err
	}
	label := c.label
	if !cmd.Flags().Changed("label") {
		var suffix [8]byte
		_, _ = rand.Read(suffix[:]) // crypto/rand.Read fills its buffer or terminates the process.
		label = fmt.Sprintf("hb-rent-%x", suffix)
	}
	detail := fmt.Sprintf("Create on-demand %s: %dx %s in %s, label %q. Estimated GPU price: %s/hour (not guaranteed).",
		machine, c.count, c.gpu, c.region, label, usd(option.CostPerHourCents))
	if machine == hyperbolic.RentalTypeBareMetal {
		detail += " Network: " + c.network + "."
	}
	if c.sshKey != 0 {
		detail += fmt.Sprintf(" Saved SSH key: %d.", c.sshKey)
	}
	if c.yes {
		if _, err := fmt.Fprintln(cmd.ErrOrStderr(), detail); err != nil {
			return err
		}
	} else if err := command.Confirm(cmd, c.JSON(), false, detail); err != nil {
		return err
	}
	term := hyperbolic.TermTypeOnDemand
	p := hyperbolic.CreateRentalParams{RentalType: machine, GPUType: &c.gpu, GPUCount: c.count, Region: &c.region, Label: &label, TermType: &term}
	if c.network != "" {
		network := hyperbolic.CreateRentalParamsNetworkType(c.network)
		p.NetworkType = &network
	}
	if c.sshKey != 0 {
		p.SSHPublicKeyID = &c.sshKey
	}
	result, err := c.Client.Rentals.Create(ctx, p)
	reconcile := fmt.Sprintf("check `hb rent list --label %s --all` and `hb rent history --label %s --all` (no match is not proof it failed)", shellWord(label), shellWord(label))
	if err != nil {
		return command.MutationError("create rental", err, reconcile)
	}
	if result.RentalID == "" {
		return command.MutationError("create rental", fmt.Errorf("API did not return a rental ID: %w", hyperbolic.ErrOutcomeUnknown), reconcile)
	}
	if c.JSON() {
		return command.WriteJSON(cmd, result)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Rental created: %s (label %q)\n", terminalText(result.RentalID), label)
	return err
}

func (c *createCommander) selectOption(options []rentaloptions.RentalOption, machine hyperbolic.RentalType) (rentaloptions.RentalOption, error) {
	var matches []rentaloptions.RentalOption
	for _, o := range options {
		if o.GPUType != c.gpu || o.Region != c.region || o.GPUCount != c.count || o.MachineType != string(machine) ||
			o.SpotOnly || !o.Enabled || (o.TotalAvailable != nil && *o.TotalAvailable < c.count) {
			continue
		}
		if machine == hyperbolic.RentalTypeBareMetal && o.ConnectionType != c.network {
			continue
		}
		if machine == hyperbolic.RentalTypeVirtualMachine && o.ConnectionType != "" && o.ConnectionType != string(hyperbolic.ConnectionTypeEthernet) {
			continue
		}
		matches = append(matches, o)
	}
	if len(matches) == 0 {
		return rentaloptions.RentalOption{}, errors.New("no available on-demand option with that exact GPU model, count, region and machine type; check `hb rent options`")
	}
	if len(matches) > 1 {
		return rentaloptions.RentalOption{}, errors.New("more than one available on-demand option matches this selection; choose a different configuration")
	}
	if matches[0].CostPerHourCents < 0 {
		return rentaloptions.RentalOption{}, errors.New("matched option has an invalid hourly price")
	}
	return matches[0], nil
}

// shellWord makes a label or ID safe to copy into a shell as one argument.
func shellWord(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }

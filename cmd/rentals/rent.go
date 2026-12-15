package rentals

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/rentalcmd"
	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
	"github.com/HyperbolicLabs/hb/internal/sshkey"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const rentShortDesc = "Rent an exact GPU model"

const rentLongDesc = `Rent the cheapest available offer for an exact GPU model (case-insensitive).
By default, rent one GPU in a VM on demand. Use hb gpus to compare prices.

Review the current total hourly rate and the SSH public key before renting.
If no key is saved, pass --ssh-key FILE.pub. If multiple keys are saved,
select one with --ssh-key-id from hb ssh-key list. Use --yes to confirm
without prompting; it is required in scripts and with --json.

Print the rental ID. With --wait, show the ID on stderr immediately, but
wait for SSH on all nodes before printing the result on stdout. Waiting or
disconnecting does not end billing; use hb terminate ID.`

// The SDK does not yet define a constant for the spot term.
const termTypeSpot hyperbolic.TermType = "spot"

type rentCommander struct {
	session  rentalcmd.Session
	count    int
	region   string
	machine  string
	label    string
	sshKey   string
	sshKeyID int
	spot     bool
	wait     bool
	timeout  time.Duration
	output   command.Output
	yes      bool

	model          string
	rentalType     hyperbolic.RentalType
	rentalLabel    string
	generatedLabel bool
	publicKey      sshkey.Public
	confirmYes     bool

	// Fields so tests can poll quickly and fake the SSH probe.
	pollInterval time.Duration
	ready        func(context.Context, hyperbolic.SSHEndpoint) bool
}

// NewRentCmd creates the command that purchases a GPU rental.
func NewRentCmd() *naja.Command { return newRentCmd(&rentCommander{}) }

func newRentCmd(cmder *rentCommander) *naja.Command {
	if cmder.pollInterval == 0 {
		cmder.pollInterval = defaultPollInterval
	}
	if cmder.ready == nil {
		cmder.ready = sshcmd.Ready
	}
	cmd := &naja.Command{
		Use:   "rent MODEL",
		Short: rentShortDesc,
		Long:  rentLongDesc,
		Example: `  hb rent h100 --wait
  hb rent h100 --count 8 --region us-central-1 --label training --ssh-key-id 42
  id=$(hb rent h100 --ssh-key ~/.ssh/id_ed25519.pub --yes)`,
		SilenceUsage: true,
		PreRunE: func(cmd *naja.Command, args []string) error {
			return cmder.prepare(cmd, args)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.session.AddFlags(cmd)
	flags := cmd.Flags()
	flags.NewVar(&cmder.count, "count", 1, "number of GPUs")
	flags.NewVar(&cmder.region, "region", "", "region to rent in; the cheapest available when unset")
	flags.NewVar(&cmder.machine, "type", "vm", "machine type: vm or bare-metal")
	flags.NewVar(&cmder.label, "label", "", "label for the rental; hb-<random> when unset")
	flags.NewVar(&cmder.sshKey, "ssh-key", "", "public key file to authorize and save to your account if not already saved")
	flags.NewVar(&cmder.sshKeyID, "ssh-key-id", 0, "saved SSH key ID to authorize, from hb ssh-key list")
	flags.NewVar(&cmder.spot, "spot", false, "rent at the spot price")
	flags.NewVar(&cmder.wait, "wait", false, "wait until the rental accepts SSH")
	flags.NewVar(&cmder.timeout, "timeout", defaultWaitTimeout, "how long --wait waits")
	cmder.output.AddFlags(cmd)
	command.AddYesFlag(cmd, &cmder.yes)
	cmd.SetFlagErrorFunc(func(_ *naja.Command, err error) error {
		// A parse error can occur after --yes has already been set.
		cmder.yes = false
		return err
	})
	return cmd
}

func (c *rentCommander) prepare(cmd *naja.Command, args []string) error {
	c.confirmYes, c.yes = c.yes, false
	c.publicKey = sshkey.Public{}
	if len(args) == 0 {
		return errors.New("MODEL is required, e.g. `hb rent h100`; run `hb gpus` to browse")
	}
	if err := naja.ExactArgs(1)(cmd, args); err != nil {
		return err
	}
	c.model = args[0]
	if strings.TrimSpace(c.model) == "" {
		return errors.New("MODEL must not be empty; run `hb gpus` to browse")
	}
	if c.count < 1 {
		return errors.New("--count must be 1 or more")
	}
	if c.timeout <= 0 {
		return errors.New("--timeout must be more than 0")
	}
	if err := c.output.Prepare(cmd); err != nil {
		return err
	}
	flags := cmd.Flags()
	if flags.Changed("region") && strings.TrimSpace(c.region) == "" {
		return errors.New("--region must not be empty")
	}
	if flags.Changed("ssh-key") && flags.Changed("ssh-key-id") {
		return errors.New("choose either --ssh-key or --ssh-key-id, not both")
	}
	if flags.Changed("ssh-key") && strings.TrimSpace(c.sshKey) == "" {
		return errors.New("--ssh-key needs a public key file")
	}
	if flags.Changed("ssh-key-id") && c.sshKeyID <= 0 {
		return errors.New("--ssh-key-id must be a positive ID from `hb ssh-key list`")
	}
	c.generatedLabel = !flags.Changed("label")
	c.rentalLabel = c.label
	if c.generatedLabel {
		c.rentalLabel = "hb-" + rand.Text()
	} else if strings.TrimSpace(c.label) == "" || strings.ContainsFunc(c.label, unicode.IsControl) {
		return errors.New("--label must not be empty or contain control characters")
	}
	switch c.machine {
	case "vm", string(hyperbolic.RentalTypeVirtualMachine):
		c.rentalType = hyperbolic.RentalTypeVirtualMachine
	case string(hyperbolic.RentalTypeBareMetal):
		c.rentalType = hyperbolic.RentalTypeBareMetal
	default:
		return fmt.Errorf("--type must be vm or bare-metal, not %q", c.machine)
	}
	if err := c.session.Prepare(cmd); err != nil {
		return err
	}
	if err := command.CheckConfirmation(cmd, c.output.JSON(), c.confirmYes); err != nil {
		return err
	}
	if c.sshKey != "" {
		key, err := sshkey.Read(c.sshKey)
		if err != nil {
			return fmt.Errorf("--ssh-key: %w", err)
		}
		c.publicKey = key
	}
	c.session.Styled = !c.output.JSON() && ui.Styled(cmd.ErrOrStderr())
	return nil
}

func (c *rentCommander) run(cmd *naja.Command) error {
	ctx, out, errw := cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr()

	option, err := c.choose(ctx)
	if err != nil {
		return err
	}
	key, err := c.chooseSSHKey(ctx)
	if err != nil {
		return err
	}
	if err := c.confirmPurchase(cmd, option, key.detail); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	keyID, err := c.authorizeSSHKey(ctx, key)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	started := time.Now()
	id, created, err := c.create(ctx, option, keyID)
	if hyperbolic.IsOutcomeUnknown(err) {
		id = c.recoverByLabel(ctx, started, option)
		if id == "" {
			return fmt.Errorf("could not tell whether the rental was created: %w; before trying again, run `hb status` with the same API settings and look for label %q in region %q (a missing or ambiguous match does not prove the outcome)", err, c.rentalLabel, option.Region)
		}
		c.session.Say(errw, ui.Warn, fmt.Sprintf("The request failed partway, but rental %s was created.", em(id)))
	} else if c.spot && hyperbolic.HasCode(err, "SPOT_RENTAL_UNAVAILABLE") {
		return fmt.Errorf("spot rental refused; run `%s` to check capacity: %w", c.compareCommand(c.count), err)
	} else if err != nil {
		return command.APIError("could not rent", err)
	}

	if !c.wait {
		c.session.Say(errw, ui.Good, fmt.Sprintf("Rental %s is starting. Check: %s    Wait for SSH: %s    End: %s",
			em(id), em("hb status "+id), em("hb wait "+id), em("hb terminate "+id)))
		if c.output.JSON() && created != nil {
			return printJSON(out, created)
		}
		if c.output.JSON() {
			return printJSON(out, map[string]string{"rentalId": id})
		}
		return println(out, id)
	}

	c.session.Say(errw, ui.Good, fmt.Sprintf("Rental %s is starting. Waiting for SSH… Check: %s    End: %s",
		em(id), em("hb status "+id), em("hb terminate "+id)))
	r, err := c.waitReady(ctx, errw, id)
	if err != nil {
		return err
	}
	c.session.Say(errw, ui.Good, fmt.Sprintf("Rental %s accepts SSH. Connect: %s    End: %s", em(id), em("hb ssh "+id), em("hb terminate "+id)))
	if c.output.JSON() {
		return printJSON(out, r)
	}
	return println(out, id)
}

func (c *rentCommander) confirmPurchase(cmd *naja.Command, option rentaloptions.RentalOption, keyDetail string) error {
	detail := fmt.Sprintf("%q · %d × %s · %s · %s · %s · %s/hr total (current rate)\n%s",
		c.rentalLabel, c.count, option.GPUType, c.machineName(), option.Region, c.term(), dollars(c.price(option)), keyDetail)
	if c.spot {
		notice := "with no fixed notice"
		if n := option.SpotNoticeSeconds; n != nil {
			notice = fmt.Sprintf("with %s notice", time.Duration(*n)*time.Second)
		}
		detail += "\nSpot rentals can be taken back " + notice + "."
	}
	detail += "\nBilling continues after you disconnect; use `hb terminate ID` to end the rental."
	if c.confirmYes {
		_, err := fmt.Fprintln(cmd.ErrOrStderr(), detail)
		return err
	}
	return command.Confirm(cmd, c.output.JSON(), c.confirmYes, detail)
}

func (c *rentCommander) machineName() string {
	if c.rentalType == hyperbolic.RentalTypeBareMetal {
		return "bare metal"
	}
	return "VM"
}

func (c *rentCommander) choose(ctx context.Context) (rentaloptions.RentalOption, error) {
	var options []rentaloptions.RentalOption
	err := c.session.Call(ctx, "Checking GPU availability", func(ctx context.Context) (err error) {
		options, err = rentaloptions.List(ctx, c.session.Client)
		return err
	})
	if err != nil {
		return rentaloptions.RentalOption{}, err
	}
	var matches []rentaloptions.RentalOption
	counts := map[int]bool{}
	for _, o := range options {
		if !strings.EqualFold(o.GPUType, c.model) || o.MachineType != string(c.rentalType) ||
			c.region != "" && !strings.EqualFold(o.Region, c.region) || !o.Enabled || !c.rentable(o) {
			continue
		}
		counts[o.GPUCount] = true
		if o.GPUCount == c.count {
			matches = append(matches, o)
		}
	}
	if len(matches) == 0 {
		where := ""
		if c.region != "" {
			where = " in " + c.region
		}
		msg := fmt.Sprintf("no %d × %s %s is available %s%s", c.count, c.model, c.machineName(), c.term(), where)
		compareCount := c.count
		if len(counts) > 0 {
			available := slices.Sorted(maps.Keys(counts))
			sizes := make([]string, 0, len(available))
			for _, n := range available {
				sizes = append(sizes, strconv.Itoa(n))
			}
			msg += "; available sizes: " + strings.Join(sizes, ", ")
			compareCount = available[0]
		}
		return rentaloptions.RentalOption{}, fmt.Errorf("%s; compare prices: `%s`", msg, c.compareCommand(compareCount))
	}
	return slices.MinFunc(matches, func(a, b rentaloptions.RentalOption) int {
		return cmp.Compare(c.price(a), c.price(b))
	}), nil
}

func (c *rentCommander) compareCommand(count int) string {
	args := []string{"hb", "gpus", c.model, "--count", strconv.Itoa(count)}
	if c.rentalType == hyperbolic.RentalTypeBareMetal {
		args = append(args, "--type", "bare-metal")
	}
	if c.region != "" {
		args = append(args, "--region", c.region)
	}
	if c.spot {
		args = append(args, "--spot")
	}
	return sshcmd.Quote(args)
}

// rentable reports whether o has capacity for one offer on the chosen term.
func (c *rentCommander) rentable(o rentaloptions.RentalOption) bool {
	if c.spot {
		return o.SupportsSpot && o.SpotCostPerHourCents != nil && o.HasSpotCapacity()
	}
	return !o.SpotOnly && (o.TotalAvailable == nil || *o.TotalAvailable >= o.GPUCount)
}

func (c *rentCommander) price(o rentaloptions.RentalOption) float64 {
	if c.spot && o.SpotCostPerHourCents != nil {
		return *o.SpotCostPerHourCents
	}
	return o.CostPerHourCents
}

func (c *rentCommander) term() string {
	if c.spot {
		return "on spot"
	}
	return "on demand"
}

func (c *rentCommander) rentalTerm() hyperbolic.TermType {
	if c.spot {
		return termTypeSpot
	}
	return hyperbolic.TermTypeOnDemand
}

// create is never retried: the API has no idempotency key.
func (c *rentCommander) create(ctx context.Context, option rentaloptions.RentalOption, keyID int) (string, *hyperbolic.Rental, error) {
	params := hyperbolic.CreateRentalParams{
		RentalType:      c.rentalType,
		GPUCount:        c.count,
		GPUType:         hyperbolic.Ptr(option.GPUType),
		Region:          hyperbolic.Ptr(option.Region),
		Label:           hyperbolic.Ptr(c.rentalLabel),
		TermType:        hyperbolic.Ptr(c.rentalTerm()),
		SSHPublicKeyIds: &[]int{keyID},
	}
	if network := option.ConnectionType; network != "" {
		params.NetworkType = hyperbolic.Ptr(hyperbolic.CreateRentalParamsNetworkType(network))
	} else if c.rentalType == hyperbolic.RentalTypeBareMetal {
		params.NetworkType = hyperbolic.Ptr(hyperbolic.CreateRentalParamsNetworkTypeEthernet)
	}
	created, err := c.session.Client.Rentals.Create(ctx, params)
	if err != nil {
		return "", nil, err
	}
	if created == nil || created.RentalID == "" {
		return "", nil, fmt.Errorf("API acknowledged the create without a rental ID: %w", hyperbolic.ErrOutcomeUnknown)
	}
	return created.RentalID, created, nil
}

// A user label is not an idempotency key. Only reconcile the high-entropy
// label generated for this attempt, and never use an ambiguous match.
func (c *rentCommander) recoverByLabel(ctx context.Context, started time.Time, option rentaloptions.RentalOption) string {
	if !c.generatedLabel {
		return ""
	}
	for attempt := range 3 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ""
			case <-time.After(c.pollInterval):
			}
		}
		rentals, err := rental.Active(ctx, c.session.Client)
		if err != nil {
			continue
		}
		var match *hyperbolic.RentalWithStatus
		for i := range rentals {
			if rentals[i].Label.GetOrEmpty() != c.rentalLabel {
				continue
			}
			if match != nil {
				return ""
			}
			match = &rentals[i]
		}
		if match != nil {
			term, err := rental.CurrentTerm(match.CurrentTerm)
			// Allow server clock skew, but still require the order details to match.
			if err == nil && term.Type == string(c.rentalTerm()) && match.CreatedAt.After(started.Add(-time.Minute)) &&
				match.RentalType == c.rentalType && match.Region == option.Region && match.GPUCount == c.count && match.GPUType == option.GPUType {
				return match.RentalID
			}
			return ""
		}
	}
	return ""
}

func (c *rentCommander) waitReady(parent context.Context, errw io.Writer, id string) (hyperbolic.RentalWithStatus, error) {
	wait := sshWait{timeout: c.timeout, pollInterval: c.pollInterval, ready: c.ready}
	return wait.waitReady(parent, &c.session, errw, id)
}

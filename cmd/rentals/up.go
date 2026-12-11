package rentals

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const upShortDesc = "Rent a GPU machine, on demand or on spot, and optionally wait until it accepts SSH"

const upLongDesc = `Rent a GPU machine, on demand or on spot, and optionally wait until it
accepts SSH.

hb picks the cheapest available option that matches --gpu, --count, --type
and, when given, --region. Run hb gpus to see them. The rental id is printed
on stdout, so a script can capture it.

--spot rents at the spot price. Hyperbolic can take a spot machine back.

Renting is not repeated if the request fails: a failed request can still have
created a rental. Every rental hb creates gets a label (hb-<random> unless
you pass --label), and when the outcome is unknown hb looks the rental up by
that label instead of renting again.

--wait polls until every node answers on its SSH port. If it times out or you
press Ctrl+C, the rental keeps running and billing until hb rentals down.`

// TODO: use hyperbolic.TermTypeSpot once hyperbolic-go#34 is released.
const termTypeSpot hyperbolic.TermType = "spot"

const (
	defaultWaitTimeout  = 15 * time.Minute
	defaultPollInterval = 5 * time.Second
)

type upCommander struct {
	session    session
	gpu        string
	count      int
	region     string
	machine    string
	label      string
	sshKey     string
	spot       bool
	wait       bool
	timeout    time.Duration
	json       bool
	rentalType hyperbolic.RentalType
	publicKey  string

	// pollInterval and ready are fields so tests can poll quickly and fake
	// the SSH probe.
	pollInterval time.Duration
	ready        func(context.Context, hyperbolic.SSHEndpoint) bool
}

func newUpCmd(cmder *upCommander) *naja.Command {
	if cmder.pollInterval == 0 {
		cmder.pollInterval = defaultPollInterval
	}
	if cmder.ready == nil {
		cmder.ready = sshcmd.Ready
	}
	cmd := &naja.Command{
		Use:   "up",
		Short: upShortDesc,
		Long:  upLongDesc,
		Example: `  hb rentals up --gpu h100 --wait
  hb rentals up --gpu h100 --count 8 --region us-central-1 --label training
  id=$(hb rentals up --gpu h100 --ssh-key ~/.ssh/id_ed25519.pub --wait)`,
		Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.session.addFlags(cmd)
	flags := cmd.Flags()
	flags.NewVar(&cmder.gpu, "gpu", "", "GPU type to rent, as hb gpus shows it, e.g. h100 (required)")
	flags.NewVar(&cmder.count, "count", 1, "number of GPUs")
	flags.NewVar(&cmder.region, "region", "", "region to rent in; the cheapest available when unset")
	flags.NewVar(&cmder.machine, "type", "vm", "machine type: vm or bare-metal")
	flags.NewVar(&cmder.label, "label", "", "label for the rental; hb-<random> when unset")
	flags.NewVar(&cmder.sshKey, "ssh-key", "", "public key file to authorize, saved to your account if it is not already; your newest saved key when unset")
	flags.NewVar(&cmder.spot, "spot", false, "rent at the spot price")
	flags.NewVar(&cmder.wait, "wait", false, "wait until the rental accepts SSH")
	flags.NewVar(&cmder.timeout, "timeout", defaultWaitTimeout, "how long --wait waits")
	flags.NewVar(&cmder.json, "json", false, "print the rental as JSON instead of its id")
	return cmd
}

func (c *upCommander) prepare(cmd *naja.Command) error {
	if c.gpu == "" {
		return errors.New("--gpu is required, e.g. --gpu h100; run `hb gpus` to see what you can rent")
	}
	if c.count < 1 {
		return errors.New("--count must be 1 or more")
	}
	if c.wait && c.timeout <= 0 {
		return errors.New("--timeout must be more than 0")
	}
	switch c.machine {
	case "vm", string(hyperbolic.RentalTypeVirtualMachine):
		c.rentalType = hyperbolic.RentalTypeVirtualMachine
	case string(hyperbolic.RentalTypeBareMetal):
		c.rentalType = hyperbolic.RentalTypeBareMetal
	default:
		return fmt.Errorf("--type must be vm or bare-metal, not %q", c.machine)
	}
	c.publicKey = ""
	if c.sshKey != "" {
		key, err := readPublicKey(c.sshKey)
		if err != nil {
			return err
		}
		c.publicKey = key
	}
	if c.label == "" || !cmd.Flags().Changed("label") {
		c.label = randomLabel()
	}
	if err := c.session.prepare(cmd); err != nil {
		return err
	}
	c.session.styled = !c.json && ui.Styled(cmd.ErrOrStderr())
	return nil
}

func (c *upCommander) run(cmd *naja.Command) error {
	ctx, out, errw := cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr()

	option, err := c.choose(ctx)
	if err != nil {
		return err
	}
	var keyIDs *[]int
	if c.publicKey != "" {
		id, err := c.savedKeyID(ctx)
		if err != nil {
			return err
		}
		keyIDs = &[]int{id}
	}

	c.session.say(errw, ui.Muted, fmt.Sprintf("Renting %s in %s for %s %s, labelled %s.",
		em(fmt.Sprintf("%dx %s", c.count, option.GPUType)), option.Region, em(dollars(c.price(option))+"/hr"), c.term(), c.label))
	if c.spot {
		notice := "with no fixed notice"
		if n := option.SpotNoticeSeconds; n != nil {
			notice = fmt.Sprintf("with %s notice", time.Duration(*n)*time.Second)
		}
		c.session.say(errw, ui.Warn, "Spot rentals can be taken back "+notice+".")
	}
	started := time.Now()
	id, created, err := c.create(ctx, option, keyIDs)
	if hyperbolic.IsOutcomeUnknown(err) {
		found, ok := c.recoverByLabel(ctx, started)
		if !ok {
			return fmt.Errorf("could not tell whether the rental was created: %w; run `hb rentals ls` and look for label %s before trying again", err, c.label)
		}
		c.session.say(errw, ui.Warn, fmt.Sprintf("The request failed partway, but rental %s was created.", em(found.RentalID)))
		id, created = found.RentalID, nil
	} else if c.spot && hyperbolic.HasCode(err, "SPOT_RENTAL_UNAVAILABLE") {
		return fmt.Errorf("spot rental refused; run `hb spot --gpu %s` to check capacity: %w", c.gpu, err)
	} else if err != nil {
		return fmt.Errorf("could not rent: %w", err)
	}

	if !c.wait {
		c.session.say(errw, ui.Good, fmt.Sprintf("Rental %s is starting. Check it with %s.", em(id), em("hb rentals ls")))
		if c.json && created != nil {
			return printJSON(out, created)
		}
		if c.json {
			return printJSON(out, map[string]string{"rentalId": id})
		}
		return println(out, id)
	}

	r, err := c.waitReady(ctx, errw, id)
	if err != nil {
		return err
	}
	c.session.say(errw, ui.Good, fmt.Sprintf("Rental %s accepts SSH. Connect with %s.", em(id), em("hb rentals ssh "+id)))
	if c.json {
		return printJSON(out, r)
	}
	return println(out, id)
}

// choose returns the cheapest available on-demand option that matches the flags.
func (c *upCommander) choose(ctx context.Context) (rentaloptions.RentalOption, error) {
	var options []rentaloptions.RentalOption
	err := c.session.call(ctx, "Checking GPU availability", func(ctx context.Context) (err error) {
		options, err = rentaloptions.List(ctx, c.session.client)
		return err
	})
	if err != nil {
		return rentaloptions.RentalOption{}, err
	}
	var matches []rentaloptions.RentalOption
	counts := map[int]bool{}
	for _, o := range options {
		if !strings.EqualFold(o.GPUType, c.gpu) || o.MachineType != string(c.rentalType) ||
			c.region != "" && !strings.EqualFold(o.Region, c.region) {
			continue
		}
		counts[o.GPUCount] = true
		if o.GPUCount == c.count && o.Enabled && c.rentable(o) {
			matches = append(matches, o)
		}
	}
	if len(matches) == 0 {
		where := ""
		if c.region != "" {
			where = " in " + c.region
		}
		msg := fmt.Sprintf("no %s %s with %d GPUs is available %s%s", c.gpu, c.machine, c.count, c.term(), where)
		if len(counts) > 0 {
			sizes := make([]string, 0, len(counts))
			for _, n := range slices.Sorted(maps.Keys(counts)) {
				sizes = append(sizes, strconv.Itoa(n))
			}
			msg += "; it comes with " + strings.Join(sizes, ", ") + " GPUs"
		}
		return rentaloptions.RentalOption{}, fmt.Errorf("%s; run `hb gpus --gpu %s` to see what is available", msg, c.gpu)
	}
	return slices.MinFunc(matches, func(a, b rentaloptions.RentalOption) int {
		return cmp.Compare(c.price(a), c.price(b))
	}), nil
}

// rentable reports whether o has capacity on the chosen term.
func (c *upCommander) rentable(o rentaloptions.RentalOption) bool {
	if c.spot {
		return o.SupportsSpot && o.SpotCostPerHourCents != nil &&
			(o.SpotAvailable == nil || *o.SpotAvailable >= c.count)
	}
	return !o.SpotOnly && (o.TotalAvailable == nil || *o.TotalAvailable >= c.count)
}

func (c *upCommander) price(o rentaloptions.RentalOption) float64 {
	if c.spot && o.SpotCostPerHourCents != nil {
		return *o.SpotCostPerHourCents
	}
	return o.CostPerHourCents
}

func (c *upCommander) term() string {
	if c.spot {
		return "on spot"
	}
	return "on demand"
}

// savedKeyID returns the id of the --ssh-key key on the account, saving it first if needed.
func (c *upCommander) savedKeyID(ctx context.Context) (int, error) {
	var id int
	err := c.session.call(ctx, "Checking SSH keys", func(ctx context.Context) error {
		keys, err := c.session.client.SSHKeys.List(ctx)
		if err != nil {
			return fmt.Errorf("saved SSH keys: %w", err)
		}
		for _, k := range keys {
			if sameKey(k.PublicKey, c.publicKey) {
				id = k.ID
				return nil
			}
		}
		saved, err := c.session.client.SSHKeys.Create(ctx, hyperbolic.CreateSSHKeyParams{Name: hyperbolic.Ptr("added by hb"), PublicKey: c.publicKey})
		if err != nil {
			return fmt.Errorf("saving the SSH key: %w", err)
		}
		id = saved.ID
		return nil
	})
	return id, err
}

// create sends the rental request once. It is never retried, because the API
// has no idempotency key and a retry could rent twice.
func (c *upCommander) create(ctx context.Context, option rentaloptions.RentalOption, keyIDs *[]int) (string, *hyperbolic.Rental, error) {
	params := hyperbolic.CreateRentalParams{
		RentalType:      c.rentalType,
		GPUCount:        c.count,
		GPUType:         hyperbolic.Ptr(option.GPUType),
		Region:          hyperbolic.Ptr(option.Region),
		Label:           hyperbolic.Ptr(c.label),
		TermType:        hyperbolic.Ptr(hyperbolic.TermTypeOnDemand),
		SSHPublicKeyIds: keyIDs,
	}
	if c.spot {
		params.TermType = hyperbolic.Ptr(termTypeSpot)
	}
	if network := option.ConnectionType; network != "" {
		params.NetworkType = hyperbolic.Ptr(hyperbolic.CreateRentalParamsNetworkType(network))
	} else if c.rentalType == hyperbolic.RentalTypeBareMetal {
		params.NetworkType = hyperbolic.Ptr(hyperbolic.CreateRentalParamsNetworkTypeEthernet)
	}
	var created *hyperbolic.Rental
	err := c.session.call(ctx, "Renting", func(ctx context.Context) (err error) {
		created, err = c.session.client.Rentals.Create(ctx, params)
		return err
	})
	if err != nil {
		return "", nil, err
	}
	return created.RentalID, created, nil
}

// recoverByLabel looks for the rental an ambiguous create may have made. The
// API can take a moment to list it, so it checks a few times.
func (c *upCommander) recoverByLabel(ctx context.Context, started time.Time) (hyperbolic.RentalWithStatus, bool) {
	for attempt := range 3 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return hyperbolic.RentalWithStatus{}, false
			case <-time.After(c.pollInterval):
			}
		}
		rentals, err := rental.Active(ctx, c.session.client)
		if err != nil {
			continue
		}
		for _, r := range rentals {
			// A minute of slack covers clock skew between this machine and the API.
			if r.Label.GetOrEmpty() == c.label && r.CreatedAt.After(started.Add(-time.Minute)) {
				return r, true
			}
		}
	}
	return hyperbolic.RentalWithStatus{}, false
}

// waitReady polls until every node of the rental answers on its SSH port.
func (c *upCommander) waitReady(parent context.Context, errw io.Writer, id string) (hyperbolic.RentalWithStatus, error) {
	ctx, cancel := context.WithTimeout(parent, c.timeout)
	defer cancel()
	stillRunning := fmt.Sprintf("it is still running and billing; check it with `hb rentals ls`, or terminate it with `hb rentals down %s`", id)

	var last hyperbolic.RentalStatus
	for {
		r, err := rental.Get(ctx, c.session.client, id)
		switch {
		case errors.Is(err, rental.ErrEnded):
			return r, fmt.Errorf("rental %s ended before it accepted SSH", id)
		case err != nil && ctx.Err() == nil:
			c.session.say(errw, ui.Warn, fmt.Sprintf("%v; retrying in %s", err, c.pollInterval))
		case err == nil:
			if r.Status != last {
				c.session.say(errw, ui.Muted, fmt.Sprintf("%s is %s.", id, r.Status))
				last = r.Status
			}
			switch r.Status {
			case hyperbolic.RentalStatusFailed, hyperbolic.RentalStatusTerminating, hyperbolic.RentalStatusTerminated:
				return r, fmt.Errorf("rental %s is %s, so it will not accept SSH", id, r.Status)
			case hyperbolic.RentalStatusRunning:
				if len(r.SSHEndpoints) > 0 && c.allReady(ctx, r.SSHEndpoints) {
					return r, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			if parent.Err() != nil {
				return r, fmt.Errorf("stopped waiting for rental %s; %s", id, stillRunning)
			}
			return r, fmt.Errorf("rental %s did not accept SSH within %s; %s", id, c.timeout, stillRunning)
		case <-time.After(c.pollInterval):
		}
	}
}

func (c *upCommander) allReady(ctx context.Context, endpoints []hyperbolic.SSHEndpoint) bool {
	for _, ep := range endpoints {
		if !c.ready(ctx, ep) {
			return false
		}
	}
	return true
}

// readPublicKey reads an OpenSSH public key file.
func readPublicKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("--ssh-key: %w", err)
	}
	key := strings.TrimSpace(string(data))
	fields := strings.Fields(key)
	if len(fields) < 2 || !isKeyType(fields[0]) {
		return "", fmt.Errorf("--ssh-key: %s is not an OpenSSH public key; pass the .pub file", path)
	}
	return key, nil
}

// isKeyType reports whether t names an OpenSSH public key type, such as ssh-ed25519.
func isKeyType(t string) bool {
	for _, prefix := range []string{"ssh-", "ecdsa-", "sk-"} {
		if strings.HasPrefix(t, prefix) {
			return true
		}
	}
	return false
}

// sameKey compares the key type and data, ignoring the comment.
func sameKey(a, b string) bool {
	fa, fb := strings.Fields(a), strings.Fields(b)
	return len(fa) >= 2 && len(fb) >= 2 && fa[0] == fb[0] && fa[1] == fb[1]
}

func randomLabel() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return "hb-" + hex.EncodeToString(b)
}

// Package gpus holds the commands that read rental options from the API:
// hb gpus, which lists them, and hb spot, which watches for spot capacity.
package gpus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"charm.land/lipgloss/v2"
	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const (
	defaultInterval = 30 * time.Second
	clearScreen     = "\x1b[2J\x1b[H"
)

// Each call makes the API ask every provider for live capacity, so keep
// polling slow. Tests can override this on their own query, not globally.
const minInterval = 10 * time.Second

// query is the flags and state hb gpus and hb spot share.
type query struct {
	filter   rentaloptions.Filter
	gpu      string
	machine  string
	apiURL   string
	json     bool
	interval time.Duration

	minimumInterval time.Duration
	client          *hyperbolic.Client
	hasKey          bool
	styled          bool
}

func (q *query) addFlags(cmd *naja.Command) {
	flags := cmd.Flags()
	flags.NewVar(&q.gpu, "gpu", "", "GPU model search (alternative to QUERY)")
	flags.NewVar(&q.filter.Region, "region", "", "only this region, e.g. us-east-4")
	flags.NewVar(&q.filter.Count, "count", 0, "only offers with exactly this many GPUs; show total hourly prices")
	flags.NewVar(&q.filter.MinCount, "min-count", 0, "only options with at least this many GPUs")
	flags.NewVar(&q.machine, "type", "", "machine type: vm or bare-metal")
	flags.NewVar(&q.json, "json", false, "print the matching options as JSON")
	flags.NewVar(&q.interval, "interval", defaultInterval, fmt.Sprintf("time between polls (minimum %s)", q.minInterval()))
	config.AddAPIURLFlag(cmd, &q.apiURL)
}

func (q *query) minInterval() time.Duration {
	if q.minimumInterval > 0 {
		return q.minimumInterval
	}
	return minInterval
}

// prepare resolves configuration, validates flags and builds the SDK client.
func (q *query) prepare(cmd *naja.Command, args []string) error {
	flags := cmd.Flags()
	q.filter.GPU = q.gpu
	if len(args) > 0 {
		if flags.Changed("gpu") {
			return errors.New("use either QUERY or --gpu, not both")
		}
		q.filter.GPU = args[0]
	}
	if flags.Changed("count") {
		if flags.Changed("min-count") {
			return errors.New("use either --count or --min-count, not both")
		}
		if q.filter.Count < 1 {
			return errors.New("--count must be at least 1")
		}
	}
	switch {
	case q.machine == "vm":
		q.filter.MachineType = string(hyperbolic.RentalTypeVirtualMachine)
	case q.machine == string(hyperbolic.RentalTypeBareMetal):
		q.filter.MachineType = string(hyperbolic.RentalTypeBareMetal)
	case !flags.Changed("type"):
		q.filter.MachineType = ""
	default:
		return errors.New("--type must be vm or bare-metal")
	}
	if q.filter.MinCount < 0 {
		return errors.New("--min-count must be 0 or more")
	}
	if q.interval < q.minInterval() {
		return fmt.Errorf("--interval must be at least %s", q.minInterval())
	}
	apiURL, err := config.ResolveAPIURL(cmd, q.apiURL)
	if err != nil {
		return err
	}
	q.apiURL = apiURL
	if err := client.ValidateBaseURL(q.apiURL); err != nil {
		return fmt.Errorf("not a valid API URL: %w", err)
	}
	key, _, err := config.APIKey()
	if err != nil {
		return err
	}
	q.client, err = client.New(q.apiURL, key)
	if err != nil {
		return err
	}
	q.hasKey = key != ""
	q.styled = !q.json && ui.Styled(cmd.OutOrStdout())
	return nil
}

// fetch returns the rental options that match the filter.
func (q *query) fetch(ctx context.Context) ([]rentaloptions.RentalOption, error) {
	var options []rentaloptions.RentalOption
	load := func(ctx context.Context) (err error) {
		options, err = rentaloptions.List(ctx, q.client)
		if q.hasKey && hyperbolic.IsUnauthorized(err) {
			return fmt.Errorf("API rejected the API key (HTTP %d); run `hb account key` to see which key is in use: %w", hyperbolic.StatusCode(err), err)
		}
		return err
	}
	var err error
	if q.styled {
		err = ui.Spin(ctx, "Checking GPU availability", load)
	} else {
		err = load(ctx)
	}
	if err != nil {
		return nil, err
	}
	return q.filter.Apply(options), nil
}

// watchHeader stamps one poll of a repeating view, clearing the screen first on a terminal.
func (q *query) watchHeader(w io.Writer) string {
	header := fmt.Sprintf("%s  refreshing every %s, Ctrl+C to stop", time.Now().UTC().Format(time.RFC3339), q.interval)
	if ui.IsTerminal(w) {
		return clearScreen + ui.Paint(header, ui.Muted)
	}
	return header
}

// poll calls fn every interval until ctx is cancelled, which is how Ctrl+C
// ends it. A failed poll is reported on errw and retried.
func poll(ctx context.Context, interval time.Duration, errw io.Writer, fn func(context.Context) error) error {
	for {
		if err := fn(ctx); err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return nil
			}
			_, _ = fmt.Fprintf(errw, "%v; retrying in %s\n", err, interval)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
	}
}

// printJSON writes options as indented JSON, or as one line when compact.
func printJSON(w io.Writer, options []rentaloptions.RentalOption, compact bool) error {
	enc := json.NewEncoder(w)
	if !compact {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(options)
}

// println writes to w, dropping colors the destination cannot show.
func println(w io.Writer, text string) error {
	_, err := lipgloss.Fprintln(w, text)
	return err
}

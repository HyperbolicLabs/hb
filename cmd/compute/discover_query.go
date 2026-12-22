package compute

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
	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
	auth "github.com/HyperbolicLabs/hb/internal/session"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const (
	defaultDiscoverInterval = 30 * time.Second
	discoverClearScreen     = "\x1b[2J\x1b[H"
)

// Each call makes the API ask every provider for live capacity, so keep
// polling slow. Tests can override this on their own query, not globally.
const minDiscoverInterval = 10 * time.Second

type discoverQuery struct {
	filter   rentaloptions.Filter
	gpu      string
	machine  string
	apiURL   string
	json     bool
	interval time.Duration

	minimumInterval time.Duration
	resolved        client.Resolved
	hasCredential   bool
	styled          bool
}

func (q *discoverQuery) addFlags(cmd *naja.Command) {
	flags := cmd.Flags()
	flags.NewVar(&q.gpu, "gpu", "", "GPU model search (alternative to MODEL)")
	flags.NewVar(&q.filter.Region, "region", "", "only this region, e.g. us-east-4")
	flags.NewVar(&q.filter.Count, "count", 0, "only offers with exactly this many GPUs; show total hourly prices")
	flags.NewVar(&q.filter.MinCount, "min-count", 0, "only options with at least this many GPUs")
	flags.NewVar(&q.machine, "type", "", "machine type: vm or bare-metal")
	flags.NewVar(&q.json, "json", false, "print the matching options as JSON")
	flags.NewVar(&q.interval, "interval", defaultDiscoverInterval, fmt.Sprintf("time between polls (minimum %s)", q.minInterval()))
	config.AddAPIURLFlag(cmd, &q.apiURL)
	config.AddContextFlag(cmd)
}

func (q *discoverQuery) minInterval() time.Duration {
	if q.minimumInterval > 0 {
		return q.minimumInterval
	}
	return minDiscoverInterval
}

// prepare resolves configuration, validates flags and builds the SDK client.
func (q *discoverQuery) prepare(cmd *naja.Command, args []string) error {
	flags := cmd.Flags()
	selector, err := config.ContextFlag(cmd)
	if err != nil {
		return err
	}
	q.filter.GPU = q.gpu
	if len(args) > 0 {
		if flags.Changed("gpu") {
			return errors.New("use either MODEL or --gpu, not both")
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
	resolved, err := client.ResolveContext(apiURL, client.AuthOptional, selector)
	if err != nil {
		return err
	}
	q.apiURL, q.resolved = apiURL, resolved
	q.hasCredential = !resolved.Anonymous
	q.styled = !q.json && ui.Styled(cmd.OutOrStdout())
	return nil
}

// list is the only public GET that can fall back to anonymous access. Never
// retry an API key, a permissions failure (403), or a changed login.
func (q *discoverQuery) list(ctx context.Context, errw io.Writer) ([]rentaloptions.RentalOption, error) {
	var options []rentaloptions.RentalOption
	err := q.resolved.Ready(ctx)
	if err == nil {
		options, err = rentaloptions.List(ctx, q.resolved.Client)
	}
	if err == nil {
		q.hasCredential = !q.resolved.Anonymous
		return options, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	permanent := errors.Is(err, auth.ErrLoginRequired) || hyperbolic.StatusCode(err) == 401
	if q.resolved.HasContext() || !q.resolved.UsesSession() || (!permanent && !errors.Is(err, auth.ErrRefresh)) {
		if !q.resolved.Anonymous && hyperbolic.IsUnauthorized(err) {
			return nil, command.APIError("list GPU options", err)
		}
		return nil, err
	}
	public, err := client.New(q.apiURL, "")
	if err != nil {
		return nil, err
	}
	// Stay public after rejection. On a transient issuer outage, try the
	// original login again next poll without warning on every iteration.
	if permanent {
		q.resolved = client.Resolved{Client: public, Anonymous: true}
	}
	if q.hasCredential {
		msg := "Could not refresh the saved sign-in; showing public availability without account pricing."
		if permanent {
			msg = "Saved sign-in rejected; showing public availability without account pricing. Run `hb login` to sign in again."
		}
		_, _ = fmt.Fprintln(errw, msg)
	}
	q.hasCredential = false
	return rentaloptions.List(ctx, public)
}

// fetch returns the rental options that match the filter.
func (q *discoverQuery) fetch(ctx context.Context, errw io.Writer) ([]rentaloptions.RentalOption, error) {
	var options []rentaloptions.RentalOption
	load := func(ctx context.Context) (err error) {
		options, err = q.list(ctx, errw)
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
func (q *discoverQuery) watchHeader(w io.Writer) string {
	header := fmt.Sprintf("%s  refreshing every %s, Ctrl+C to stop", time.Now().UTC().Format(time.RFC3339), q.interval)
	if ui.IsTerminal(w) {
		return discoverClearScreen + ui.Paint(header, ui.Muted)
	}
	return header
}

// pollDiscover calls fn every interval until ctx is cancelled, which is how Ctrl+C
// ends it. A failed poll is reported on errw and retried.
func pollDiscover(ctx context.Context, interval time.Duration, errw io.Writer, fn func(context.Context) error) error {
	for {
		if err := fn(ctx); err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return nil
			}
			if errors.Is(err, auth.ErrLoginChanged) || hyperbolic.IsUnauthorized(err) {
				return err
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

// printDiscoverJSON writes options as indented JSON, or as one line when compact.
func printDiscoverJSON(w io.Writer, options []rentaloptions.RentalOption, compact bool) error {
	enc := json.NewEncoder(w)
	if !compact {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(options)
}

// printDiscover writes to w, dropping colors the destination cannot show.
func printDiscover(w io.Writer, text string) error {
	_, err := lipgloss.Fprintln(w, text)
	return err
}

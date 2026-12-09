// Package gpus holds the commands that read rental options from the API:
// hb gpus, which lists them, and hb spot, which watches for spot capacity.
package gpus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/api"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

// EnvAPIURL names the environment variable that sets the default --api-url.
const EnvAPIURL = "HYPERBOLIC_API_URL"

const (
	defaultInterval = 30 * time.Second
	clearScreen     = "\x1b[2J\x1b[H"
)

// Each call makes the API ask every provider for live capacity, so keep
// polling slow. A variable only so tests can poll faster.
var minInterval = 10 * time.Second

// query is the flags and state hb gpus and hb spot share.
type query struct {
	filter   api.Filter
	apiURL   string
	json     bool
	interval time.Duration

	client *api.Client
	styled bool
}

// APIURLFlag registers --api-url on cmd, defaulting to HYPERBOLIC_API_URL.
func APIURLFlag(cmd *naja.Command, target *string) {
	fallback := api.DefaultBaseURL
	if env := os.Getenv(EnvAPIURL); env != "" {
		fallback = env
	}
	cmd.Flags().NewVar(target, "api-url", fallback, "API to query (env "+EnvAPIURL+")")
}

// ValidateAPIURL rejects a value that is not an absolute URL.
func ValidateAPIURL(raw string) error {
	if u, err := url.Parse(raw); err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("%q is not a valid API URL", raw)
	}
	return nil
}

func (q *query) addFlags(cmd *naja.Command) {
	flags := cmd.Flags()
	flags.NewVar(&q.filter.GPU, "gpu", "", "only GPU types containing this text, e.g. h100")
	flags.NewVar(&q.filter.Region, "region", "", "only this region, e.g. us-east-4")
	flags.NewVar(&q.filter.MinCount, "min-count", 0, "only options with at least this many GPUs")
	flags.NewVar(&q.json, "json", false, "print the matching options as JSON")
	flags.NewVar(&q.interval, "interval", defaultInterval, fmt.Sprintf("time between polls (minimum %s)", minInterval))
	APIURLFlag(cmd, &q.apiURL)
}

// prepare validates the flags and builds the API client. Call it first in RunE.
func (q *query) prepare(cmd *naja.Command) error {
	if q.filter.MinCount < 0 {
		return errors.New("--min-count must be 0 or more")
	}
	if q.interval < minInterval {
		return fmt.Errorf("--interval must be at least %s", minInterval)
	}
	if err := ValidateAPIURL(q.apiURL); err != nil {
		return err
	}
	key, _, err := config.APIKey()
	if err != nil {
		return err
	}
	q.client = api.New(q.apiURL, key)
	q.styled = !q.json && ui.Styled(cmd.OutOrStdout())
	return nil
}

// fetch returns the rental options that match the filter.
func (q *query) fetch(ctx context.Context) ([]api.RentalOption, error) {
	var options []api.RentalOption
	load := func(ctx context.Context) (err error) {
		options, err = q.client.RentalOptions(ctx)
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
func printJSON(w io.Writer, options []api.RentalOption, compact bool) error {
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

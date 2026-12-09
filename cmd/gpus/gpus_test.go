package gpus

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/config"
	api "github.com/HyperbolicLabs/hb/internal/rentaloptions"
)

func ptr[T any](v T) *T { return &v }

var (
	h100Single = api.RentalOption{Enabled: true, GPUType: "h100", GPUCount: 1, Region: "us-east-1", MachineType: "virtual-machine", CostPerHourCents: 349}
	rtxEight   = api.RentalOption{Enabled: true, GPUType: "rtx-6000-pro", GPUCount: 8, Region: "us-east-4", MachineType: "virtual-machine", CostPerHourCents: 1672, TotalAvailable: ptr(218)}
)

func rtxEightWithSpot() api.RentalOption {
	o := rtxEight
	o.SupportsSpot = true
	o.SpotCostPerHourCents = ptr(1032.0)
	o.SpotAvailable = ptr(192)
	o.SpotNoticeSeconds = ptr(300)
	return o
}

// fakeAPI serves each response in turn, repeating the last, and counts requests.
type fakeAPI struct {
	*httptest.Server
	requests atomic.Int32
	lastAuth atomic.Value
}

func newFakeAPI(t *testing.T, responses ...any) *fakeAPI {
	t.Helper()
	// Keep the developer's own key and config out of the tests.
	t.Setenv(config.EnvAPIKey, "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIURL, "")

	f := &fakeAPI{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(f.requests.Add(1))
		f.lastAuth.Store(r.Header.Get("Authorization"))
		switch body := responses[min(n, len(responses))-1].(type) {
		case int:
			w.WriteHeader(body)
		default:
			_ = json.NewEncoder(w).Encode(body)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

type result struct {
	stdout, stderr string
	err            error
}

func run(ctx context.Context, cmd *naja.Command, args ...string) result {
	var stdout, stderr bytes.Buffer
	cmd.SetArgs(args)
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	err := cmd.ExecuteContext(ctx)
	return result{stdout.String(), stderr.String(), err}
}

func TestGpusTable(t *testing.T) {
	disabled := h100Single
	disabled.Enabled = false
	unrentableSpot := rtxEight
	unrentableSpot.SpotAvailable = ptr(192)
	spotOnly := rtxEightWithSpot()
	spotOnly.SpotOnly = true

	for _, tc := range []struct {
		name    string
		options []api.RentalOption
		want    string
	}{
		{
			"a GPU count where the provider reports one, yes where it does not",
			[]api.RentalOption{h100Single, rtxEight},
			`GPU           COUNT  REGION     MACHINE            $/HR  $/GPU/HR  ON-DEMAND  SPOT $/HR  SPOT
h100              1  us-east-1  virtual-machine   $3.49     $3.49  yes                -  -
rtx-6000-pro      8  us-east-4  virtual-machine  $16.72     $2.09  218 GPUs           -  -`,
		},
		{"spot price and count of an option offered on spot", []api.RentalOption{rtxEightWithSpot()}, `218 GPUs +\$10\.32  192 GPUs$`},
		{"spot capacity the caller cannot rent has no price", []api.RentalOption{unrentableSpot}, `218 GPUs +-  192 GPUs$`},
		{"a disabled option is not available on demand", []api.RentalOption{disabled}, ` no +-  -$`},
		{"a spot-only option has no on-demand price", []api.RentalOption{spotOnly}, `virtual-machine +- +-  - +\$10\.32  192 GPUs$`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := gpusTable(tc.options, false)
			if strings.Contains(tc.want, "\n") {
				if got != tc.want {
					t.Errorf("table =\n%s\nwant\n%s", got, tc.want)
				}
			} else if !regexp.MustCompile(tc.want).MatchString(got) {
				t.Errorf("table =\n%s\nwant a match for %q", got, tc.want)
			}
		})
	}
}

func TestGpusTableStyled(t *testing.T) {
	low := rtxEight
	low.TotalAvailable = ptr(15)

	got := gpusTable([]api.RentalOption{h100Single, low}, true)
	lines := strings.Split(got, "\n")
	if !strings.Contains(lines[0], "╭") || !strings.Contains(lines[len(lines)-1], "╯") {
		t.Errorf("table is not framed:\n%s", got)
	}
	for _, want := range []string{"\x1b[32myes", "\x1b[33m15 GPUs", "\x1b[1;36mCOUNT"} {
		if !strings.Contains(got, want) {
			t.Errorf("styled table does not contain %q:\n%q", want, got)
		}
	}
}

func TestGpus(t *testing.T) {
	spot := rtxEightWithSpot()
	for _, tc := range []struct {
		name     string
		response any
		key      string
		args     []string
		want     string
		wantErr  string
	}{
		{name: "table and a hint about spot without a key", response: []api.RentalOption{h100Single}, want: "Spot prices need an API key"},
		{name: "tells a caller with a key that nothing is on spot for them", response: []api.RentalOption{h100Single}, key: "secret", want: "No spot prices: this account"},
		{name: "no hint when spot is offered", response: []api.RentalOption{spot}, key: "secret", want: "$10.32"},
		{name: "filters", response: []api.RentalOption{h100Single, rtxEight}, args: []string{"--gpu", "rtx", "--json"}, want: `"gpuType": "rtx-6000-pro"`},
		{name: "nothing matches", response: []api.RentalOption{h100Single}, args: []string{"--gpu", "nope"}, want: "No matching GPU configurations"},
		{name: "empty spot list without a key", response: []api.RentalOption{h100Single}, args: []string{"--spot"}, want: "No spot options."},
		{name: "API failure", response: http.StatusInternalServerError, wantErr: ": 500"},
		{name: "interval below the minimum", response: []api.RentalOption{}, args: []string{"--interval", "1s"}, wantErr: "--interval must be at least"},
		{name: "bad API URL", response: []api.RentalOption{}, args: []string{"--api-url", "nope"}, wantErr: "not a valid API URL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newFakeAPI(t, tc.response)
			t.Setenv(config.EnvAPIKey, tc.key)

			args := append([]string{"--api-url", srv.URL}, tc.args...)
			got := run(context.Background(), NewGpusCmd(), args...)

			if tc.wantErr != "" {
				if got.err == nil || !strings.Contains(got.err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want it to contain %q", got.err, tc.wantErr)
				}
				return
			}
			if got.err != nil {
				t.Fatalf("Execute() = %v", got.err)
			}
			if !strings.Contains(got.stdout, tc.want) {
				t.Errorf("stdout = %q, want it to contain %q", got.stdout, tc.want)
			}
			if tc.key != "" && srv.lastAuth.Load() != "Bearer "+tc.key {
				t.Errorf("Authorization = %q", srv.lastAuth.Load())
			}
		})
	}
}

func TestGpusUsesSavedKeyAndEnvAPIURL(t *testing.T) {
	srv := newFakeAPI(t, []api.RentalOption{h100Single})
	if err := config.SaveKey("saved"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvAPIURL, srv.URL)

	if got := run(context.Background(), NewGpusCmd()); got.err != nil {
		t.Fatalf("Execute() = %v", got.err)
	}
	if srv.lastAuth.Load() != "Bearer saved" {
		t.Errorf("Authorization = %q", srv.lastAuth.Load())
	}
}

func TestGpusStyledWhenColorIsForced(t *testing.T) {
	srv := newFakeAPI(t, []api.RentalOption{h100Single})
	t.Setenv("CLICOLOR_FORCE", "1")
	t.Setenv("NO_COLOR", "")

	got := run(context.Background(), NewGpusCmd(), "--api-url", srv.URL)
	if !strings.Contains(got.stdout, "╭") || !strings.Contains(got.stdout, "\x1b[") {
		t.Errorf("stdout is not styled: %q", got.stdout)
	}
}

// fastPolling lets a test poll every few milliseconds.
func fastPolling(t *testing.T) {
	t.Helper()
	old := minInterval
	minInterval = time.Millisecond
	t.Cleanup(func() { minInterval = old })
}

// cancelAfter returns a context that ends once srv has served n requests.
func cancelAfter(t *testing.T, srv *fakeAPI, n int32) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	go func() {
		for srv.requests.Load() < n && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(20 * time.Millisecond) // let the last poll print
		cancel()
	}()
	return ctx
}

func TestGpusWatch(t *testing.T) {
	fastPolling(t)
	srv := newFakeAPI(t, []api.RentalOption{h100Single}, http.StatusBadGateway, []api.RentalOption{h100Single})

	got := run(cancelAfter(t, srv, 3), NewGpusCmd(), "--api-url", srv.URL, "--watch", "--json", "--interval", "2ms")
	if got.err != nil {
		t.Fatalf("Execute() = %v", got.err)
	}
	// One line of JSON per successful poll, and the failed poll is retried.
	lines := strings.Split(strings.TrimSpace(got.stdout), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], `[{"`) {
		t.Errorf("stdout = %q", got.stdout)
	}
	if !strings.Contains(got.stderr, ": 502; retrying in 2ms") {
		t.Errorf("stderr = %q", got.stderr)
	}
}

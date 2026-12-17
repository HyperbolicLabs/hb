package compute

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

func discoverPtr[T any](v T) *T { return &v }

var (
	discoverH100Single = api.RentalOption{Enabled: true, GPUType: "h100", GPUCount: 1, Region: "us-east-1", MachineType: "virtual-machine", CostPerHourCents: 349}
	discoverRTXEight   = api.RentalOption{Enabled: true, GPUType: "rtx-6000-pro", GPUCount: 8, Region: "us-east-4", MachineType: "virtual-machine", CostPerHourCents: 1672, TotalAvailable: discoverPtr(218)}
)

func discoverRTXEightWithSpot() api.RentalOption {
	o := discoverRTXEight
	o.SupportsSpot = true
	o.SpotCostPerHourCents = discoverPtr(1032.0)
	o.SpotAvailable = discoverPtr(192)
	o.SpotNoticeSeconds = discoverPtr(300)
	return o
}

// discoverFakeAPI serves each response in turn, repeating the last, and counts requests.
type discoverFakeAPI struct {
	*httptest.Server
	requests atomic.Int32
	lastAuth atomic.Value
}

func newDiscoverFakeAPI(t *testing.T, responses ...any) *discoverFakeAPI {
	t.Helper()
	// Keep the developer's own key and config out of the tests.
	t.Setenv(config.EnvAPIKey, "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIURL, "")

	f := &discoverFakeAPI{}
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

type discoverResult struct {
	stdout, stderr string
	err            error
}

func runDiscover(ctx context.Context, cmd *naja.Command, args ...string) discoverResult {
	var stdout, stderr bytes.Buffer
	cmd.SetArgs(args)
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	err := cmd.ExecuteContext(ctx)
	return discoverResult{stdout.String(), stderr.String(), err}
}

func TestDiscoverHelp(t *testing.T) {
	srv := newDiscoverFakeAPI(t, []api.RentalOption{discoverH100Single})
	t.Setenv(config.EnvAPIURL, srv.URL)
	root := &naja.Command{Use: "hb"}
	group := &naja.Command{Use: "compute"}
	root.AddCommand(group)
	group.AddCommand(NewDiscoverCmd())

	got := runDiscover(context.Background(), root, "compute", "discover", "--help")
	if got.err != nil {
		t.Fatal(got.err)
	}
	for _, want := range []string{
		"hb compute discover [MODEL]",
		"hb compute discover rtx --min-count 8",
		"hb compute discover h100 --count 2 --type vm",
		"hb compute discover --json",
		"hb compute discover h100 --spot --watch --notify --interval 1m",
	} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("help missing %q:\n%s", want, got.stdout)
		}
	}
	if srv.requests.Load() != 0 {
		t.Error("help should not send requests")
	}
}

func TestDiscoverOverviewTable(t *testing.T) {
	disabled := discoverH100Single
	disabled.Enabled = false
	unrentableSpot := discoverRTXEight
	unrentableSpot.SpotAvailable = discoverPtr(192)
	spotOnly := discoverRTXEightWithSpot()
	spotOnly.SpotOnly = true

	for _, tc := range []struct {
		name    string
		options []api.RentalOption
		want    string
	}{
		{"an enabled option can be rented without a capacity report", []api.RentalOption{discoverH100Single}, `1 GPU +\$3\.49  - +-$`},
		{"per-GPU prices and rentable sizes, not pool totals", []api.RentalOption{discoverRTXEightWithSpot()}, `8 GPUs +\$2\.09  8 GPUs +\$1\.29$`},
		{"spot capacity the caller cannot rent is not shown", []api.RentalOption{unrentableSpot}, `8 GPUs +\$2\.09  - +-$`},
		{"a disabled option is not available on demand", []api.RentalOption{disabled}, `no +-  - +-$`},
		{"a spot-only option has no on-demand price", []api.RentalOption{spotOnly}, `virtual-machine +- +-  8 GPUs +\$1\.29$`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := discoverOverviewTable(tc.options, false)
			if !regexp.MustCompile(tc.want).MatchString(got) {
				t.Errorf("table =\n%s\nwant a match for %q", got, tc.want)
			}
		})
	}
}

func TestDiscoverOverviewTableStyled(t *testing.T) {
	got := discoverOverviewTable([]api.RentalOption{discoverH100Single, discoverRTXEight}, true)
	lines := strings.Split(got, "\n")
	if !strings.Contains(lines[0], "╭") || !strings.Contains(lines[len(lines)-1], "╯") {
		t.Errorf("table is not framed:\n%s", got)
	}
	for _, want := range []string{"\x1b[32m1 GPU", "\x1b[32m8 GPUs", "\x1b[1;36mREGION"} {
		if !strings.Contains(got, want) {
			t.Errorf("styled table does not contain %q:\n%q", want, got)
		}
	}
}

func TestDiscover(t *testing.T) {
	spot := discoverRTXEightWithSpot()
	for _, tc := range []struct {
		name     string
		response any
		key      string
		args     []string
		want     string
		wantErr  string
	}{
		{name: "table and a hint about spot without a key", response: []api.RentalOption{discoverH100Single}, want: "Spot prices require an account with spot access"},
		{name: "tells a caller with a key that nothing is on spot for them", response: []api.RentalOption{discoverH100Single}, key: "secret", want: "No spot prices: this account"},
		{name: "per-GPU price when spot is offered", response: []api.RentalOption{spot}, key: "secret", want: "$1.29"},
		{name: "filters", response: []api.RentalOption{discoverH100Single, discoverRTXEight}, args: []string{"--gpu", "rtx", "--json"}, want: `"gpuType": "rtx-6000-pro"`},
		{name: "nothing matches", response: []api.RentalOption{discoverH100Single}, args: []string{"--gpu", "nope"}, want: "No matching GPU configurations"},
		{name: "empty spot list without a key", response: []api.RentalOption{discoverH100Single}, args: []string{"--spot"}, want: "No matching spot capacity"},
		{name: "API failure", response: http.StatusInternalServerError, wantErr: ": 500"},
		{name: "interval below the minimum", response: []api.RentalOption{}, args: []string{"--interval", "1s"}, wantErr: "--interval must be at least"},
		{name: "bad API URL", response: []api.RentalOption{}, args: []string{"--api-url", "nope"}, wantErr: "not a valid API URL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newDiscoverFakeAPI(t, tc.response)
			t.Setenv(config.EnvAPIKey, tc.key)

			args := append([]string{"--api-url", srv.URL}, tc.args...)
			got := runDiscover(context.Background(), NewDiscoverCmd(), args...)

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

func TestDiscoverRejectsConflictingOrInvalidFilters(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"h100", "h200"}, "accepts at most 1 arg"},
		{[]string{"h100", "--gpu=h100"}, "either MODEL or --gpu"},
		{[]string{"--count=2", "--min-count=0"}, "either --count or --min-count"},
		{[]string{"--count=0"}, "--count must be at least 1"},
		{[]string{"--count=-1"}, "--count must be at least 1"},
		{[]string{"--min-count=-1"}, "--min-count must be 0 or more"},
		{[]string{"--type=virtual-machine"}, "--type must be vm or bare-metal"},
		{[]string{"--type="}, "--type must be vm or bare-metal"},
		{[]string{"--notify"}, "--notify requires --watch"},
		{[]string{"--spot", "--notify"}, "--notify requires --watch"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			srv := newDiscoverFakeAPI(t, []api.RentalOption{discoverH100Single})
			got := runDiscover(context.Background(), NewDiscoverCmd(), append([]string{"--api-url", srv.URL}, tc.args...)...)
			if got.err == nil || !strings.Contains(got.err.Error(), tc.want) {
				t.Errorf("error = %v, want %q", got.err, tc.want)
			}
			if srv.requests.Load() != 0 || got.stdout != "" {
				t.Errorf("invalid flags reached execution: %+v", got)
			}
		})
	}
}

func TestDiscoverExactCountShowsTotalHourlyPrices(t *testing.T) {
	spot := discoverRTXEightWithSpot()
	bareMetal := spot
	bareMetal.MachineType = "bare-metal"
	bareMetal.CostPerHourCents = 2800
	tooLarge := spot
	tooLarge.GPUCount = 16
	tooSmall := spot
	tooSmall.GPUCount = 4
	soldOut := spot
	soldOut.Region = "sold-out"
	soldOut.TotalAvailable, soldOut.SpotAvailable = discoverPtr(4), discoverPtr(4)

	srv := newDiscoverFakeAPI(t, []api.RentalOption{discoverH100Single, spot, bareMetal, tooLarge, tooSmall, soldOut})
	got := runDiscover(context.Background(), NewDiscoverCmd(), "RTX", "--api-url", srv.URL, "--count", "8", "--type", "vm")
	if got.err != nil {
		t.Fatal(got.err)
	}
	lines := strings.Split(got.stdout, "\n")
	if got := strings.Join(strings.Fields(lines[0]), " "); got != "GPU COUNT TYPE REGION ON-DEMAND/HR SPOT/HR SPOT NOTICE" {
		t.Errorf("unexpected price headers: %q", got)
	}
	if len(lines) < 2 || strings.Join(strings.Fields(lines[1]), " ") != "rtx-6000-pro 8 vm us-east-4 $16.72 $10.32 5 min" {
		t.Errorf("stdout = %q, want the 8-GPU VM's total rates", got.stdout)
	}
	if strings.Count(got.stdout, "rtx-6000-pro") != 1 || strings.Contains(got.stdout, "h100") {
		t.Errorf("stdout = %q, want only the available exact-size VM offer", got.stdout)
	}
	if !strings.Contains(got.stdout, "Prices are for the whole machine.") {
		t.Errorf("stdout does not explain rates: %q", got.stdout)
	}

	got = runDiscover(context.Background(), NewDiscoverCmd(), "--api-url", srv.URL, "--gpu", "rTx", "--count", "8", "--type", "bare-metal", "--json")
	var options []api.RentalOption
	if got.err != nil {
		t.Fatal(got.err)
	}
	if err := json.Unmarshal([]byte(got.stdout), &options); err != nil {
		t.Fatal(err)
	}
	if len(options) != 1 || options[0].MachineType != "bare-metal" || options[0].GPUCount != 8 || options[0].CostPerHourCents != 2800 {
		t.Errorf("JSON should preserve the original matching option and units: %+v", options)
	}
}

func TestDiscoverSummarizesLargestOptionsByLocation(t *testing.T) {
	srv := newDiscoverFakeAPI(t, json.RawMessage(`[
		{"enabled":true,"gpuType":"h200","region":"us-east-1","machineType":"virtual-machine","gpuCount":256,"costPerHourCents":102400,"totalAvailable":256,"nodes":[{"gpuCount":8}]},
		{"enabled":true,"gpuType":"h200","region":"us-east-1","machineType":"virtual-machine","gpuCount":256,"costPerHourCents":76800,"totalAvailable":256,"nodes":[{"gpuCount":8}]},
		{"enabled":true,"gpuType":"h200","region":"us-east-1","machineType":"virtual-machine","gpuCount":8,"costPerHourCents":2400,"supportsSpot":true,"spotAvailable":64,"spotCostPerHourCents":800},
		{"enabled":true,"gpuType":"h200","region":"us-east-1","machineType":"virtual-machine","gpuCount":64,"costPerHourCents":19200,"supportsSpot":true,"spotAvailable":64,"spotCostPerHourCents":9600,"nodes":[{"gpuCount":8}]},
		{"enabled":true,"gpuType":"h200","region":"us-east-1","machineType":"virtual-machine","gpuCount":512,"costPerHourCents":51200,"totalAvailable":256},
		{"gpuType":"h200","region":"us-east-1","machineType":"virtual-machine","gpuCount":1024,"costPerHourCents":102400},
		{"enabled":true,"gpuType":"h200","region":"us-east-1","machineType":"bare-metal","gpuCount":32,"costPerHourCents":6400},
		{"enabled":true,"gpuType":"h200","region":"us-east-2","machineType":"virtual-machine","gpuCount":16,"costPerHourCents":4800,"totalAvailable":256},
		{"enabled":true,"gpuType":"h200","region":"us-east-2","machineType":"virtual-machine","gpuCount":128,"spotOnly":true,"supportsSpot":true,"spotCostPerHourCents":12800}
	]`))
	tests := []struct {
		name string
		args []string
		rows []string
	}{
		{"one row per GPU, region and machine type", nil, []string{
			"h200 us-east-1 bare-metal 32 GPUs $2.00 - -",
			"h200 us-east-1 virtual-machine 256 GPUs (32 nodes) $3.00 64 GPUs (8 nodes) $1.50",
			"h200 us-east-2 virtual-machine 16 GPUs $3.00 128 GPUs $1.00",
		}},
		{"filter before summarizing", []string{"--region", "US-EAST-1", "--min-count", "64"}, []string{
			"h200 us-east-1 virtual-machine 256 GPUs (32 nodes) $3.00 64 GPUs (8 nodes) $1.50",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"--api-url", srv.URL}, tt.args...)
			got := runDiscover(context.Background(), NewDiscoverCmd(), args...)
			if got.err != nil {
				t.Fatal(got.err)
			}
			lines := strings.Split(strings.TrimSpace(got.stdout), "\n")
			if len(lines) != len(tt.rows)+1 {
				t.Fatalf("table =\n%s\nwant %d data rows", got.stdout, len(tt.rows))
			}
			for i, want := range tt.rows {
				if row := strings.Join(strings.Fields(lines[i+1]), " "); row != want {
					t.Errorf("row = %q, want %q", row, want)
				}
			}
		})
	}
}

func TestDiscoverJSONKeepsAllMatchingSizes(t *testing.T) {
	const response = `[{"enabled":true,"gpuType":"h100","gpuCount":1,"region":"us-east-1","unknownField":"preserved"},{"enabled":true,"gpuType":"h100","gpuCount":8,"region":"us-east-1","costPerHourCents":2400}]`
	srv := newDiscoverFakeAPI(t, json.RawMessage(response))
	got := runDiscover(context.Background(), NewDiscoverCmd(), "--api-url", srv.URL, "--json")
	if got.err != nil {
		t.Fatal(got.err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(got.stdout)); err != nil {
		t.Fatal(err)
	}
	if compact.String() != response {
		t.Errorf("JSON = %s, want %s", &compact, response)
	}
}

func TestDiscoverUsesSavedKeyAndEnvAPIURL(t *testing.T) {
	srv := newDiscoverFakeAPI(t, []api.RentalOption{discoverH100Single})
	if err := config.SaveKey("saved"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvAPIURL, srv.URL)

	if got := runDiscover(context.Background(), NewDiscoverCmd()); got.err != nil {
		t.Fatalf("Execute() = %v", got.err)
	}
	if srv.lastAuth.Load() != "Bearer saved" {
		t.Errorf("Authorization = %q", srv.lastAuth.Load())
	}
}

func TestDiscoverStyledWhenColorIsForced(t *testing.T) {
	srv := newDiscoverFakeAPI(t, []api.RentalOption{discoverH100Single})
	t.Setenv("CLICOLOR_FORCE", "1")
	t.Setenv("NO_COLOR", "")

	got := runDiscover(context.Background(), NewDiscoverCmd(), "--api-url", srv.URL)
	if !strings.Contains(got.stdout, "╭") || !strings.Contains(got.stdout, "\x1b[") {
		t.Errorf("stdout is not styled: %q", got.stdout)
	}
}

// fastDiscoverQuery lets a test poll quickly without changing another command's limits.
func fastDiscoverQuery() discoverQuery {
	return discoverQuery{minimumInterval: time.Millisecond}
}

// cancelDiscoverAfter returns a context that ends once srv has served n requests.
func cancelDiscoverAfter(t *testing.T, srv *discoverFakeAPI, n int32) context.Context {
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

func TestDiscoverWatch(t *testing.T) {
	srv := newDiscoverFakeAPI(t, []api.RentalOption{discoverH100Single}, http.StatusBadGateway, []api.RentalOption{discoverH100Single})

	cmd := newDiscoverCmd(&discoverCommander{query: fastDiscoverQuery()})
	got := runDiscover(cancelDiscoverAfter(t, srv, 3), cmd, "--api-url", srv.URL, "--watch", "--json", "--interval", "2ms")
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

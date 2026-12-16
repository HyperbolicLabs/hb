package rentaloptions

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/client"
)

func newClient(t *testing.T, baseURL, key string) *hyperbolic.Client {
	t.Helper()
	sdk, err := client.New(baseURL, key)
	if err != nil {
		t.Fatal(err)
	}
	return sdk
}

func serve(t *testing.T, status int, body string) (*httptest.Server, *http.Request) {
	t.Helper()
	got := new(http.Request)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func TestRentalOptions(t *testing.T) {
	const body = `[{"enabled":true,"costPerHourCents":349,"region":"us-east-1","gpuType":"h100","gpuCount":1,"machineType":"virtual-machine","nodes":3,"supportsSpot":true,"spotCostPerHourCents":199,"spotAvailable":4}]`
	srv, got := serve(t, http.StatusOK, body)

	options, err := List(context.Background(), newClient(t, srv.URL, "secret"))
	if err != nil {
		t.Fatalf("RentalOptions() = %v", err)
	}
	if len(options) != 1 || options[0].GPUType != "h100" || options[0].CostPerHourCents != 349 {
		t.Errorf("options = %+v", options)
	}
	if got.URL.Path != "/v2/on-demand/rental-options" {
		t.Errorf("path = %q", got.URL.Path)
	}
	if auth := got.Header.Get("Authorization"); auth != "Bearer secret" {
		t.Errorf("Authorization = %q", auth)
	}
	if !options[0].SupportsSpot || options[0].SpotCostPerHourCents == nil || *options[0].SpotCostPerHourCents != 199 {
		t.Errorf("SDK projection lost spot entitlement or pricing: %+v", options[0])
	}

	// Fields the struct does not model survive a round trip to JSON.
	out, err := json.Marshal(options)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != body {
		t.Errorf("JSON = %s, want %s", out, body)
	}
}

func TestRentalOptionsWithoutKeySendsNoAuthorization(t *testing.T) {
	srv, got := serve(t, http.StatusOK, `[]`)
	if _, err := List(context.Background(), newClient(t, srv.URL, "")); err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Header["Authorization"]; ok {
		t.Error("Authorization header sent without a key")
	}
}

func TestRentalOptionsErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		key    string
		want   string
	}{
		{"rejected key", http.StatusUnauthorized, ``, "secret", ": 401"},
		{"refused without key", http.StatusForbidden, ``, "", ": 403"},
		{"server error", http.StatusInternalServerError, ``, "", ": 500"},
		{"not a list", http.StatusOK, `{"nope":true}`, "", "decode"},
		{"not rental options", http.StatusOK, `[{"nope":true}]`, "", "does not understand"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := serve(t, tc.status, tc.body)
			_, err := List(context.Background(), newClient(t, srv.URL, tc.key))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestRentalOptionsUnreachable(t *testing.T) {
	srv, _ := serve(t, http.StatusOK, `[]`)
	srv.Close()
	_, err := List(context.Background(), newClient(t, srv.URL, ""))
	if err == nil || !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("error = %v", err)
	}
}

func TestNodeCount(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		want int
	}{
		{"single spec for multiple nodes", `{"gpuCount":256,"nodes":[{"gpuCount":8}]}`, 32},
		{"explicit node list", `{"gpuCount":12,"nodes":[{"gpuCount":8},{"gpuCount":4}]}`, 2},
		{"inconsistent specs", `{"gpuCount":10,"nodes":[{"gpuCount":8}]}`, 0},
		{"no node specs", `{"gpuCount":8}`, 0},
		{"invalid node specs", `{"gpuCount":8,"nodes":1}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var o RentalOption
			if err := json.Unmarshal([]byte(tc.data), &o); err != nil {
				t.Fatal(err)
			}
			if got := o.NodeCount(); got != tc.want {
				t.Errorf("NodeCount() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestHasSpotCapacity(t *testing.T) {
	count := func(n int) *int { return &n }
	for _, tc := range []struct {
		name   string
		option RentalOption
		want   bool
	}{
		{"enough GPUs reported", RentalOption{GPUCount: 8, SpotAvailable: count(8)}, true},
		{"too few GPUs reported", RentalOption{GPUCount: 8, SpotAvailable: count(7)}, false},
		{"sold out, even though the option supports spot", RentalOption{GPUCount: 8, SupportsSpot: true, SpotAvailable: count(0)}, false},
		{"supports spot with no count reported", RentalOption{GPUCount: 8, SupportsSpot: true}, true},
		{"no spot at all", RentalOption{GPUCount: 8}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.option.HasSpotCapacity(); got != tc.want {
				t.Errorf("HasSpotCapacity() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFilterMatchesSpotCapacityRegardlessOfEligibility(t *testing.T) {
	publicCount, soldOutCount := 8, 7
	options := []RentalOption{
		{GPUType: "h100", GPUCount: 8, SpotAvailable: &publicCount},
		{GPUType: "h200", GPUCount: 8, SupportsSpot: true, SpotAvailable: &soldOutCount},
		{GPUType: "rtx", GPUCount: 8, SupportsSpot: true},
	}
	got := (Filter{SpotOnly: true}).Apply(options)
	if len(got) != 2 || got[0].GPUType != "h100" || got[1].GPUType != "rtx" {
		t.Errorf("Apply() = %+v, want public h100 and eligible rtx, not sold-out h200", got)
	}
}

func TestFilterApply(t *testing.T) {
	options := []RentalOption{
		{GPUType: "rtx-6000-pro", GPUCount: 8, Region: "us-east-4", MachineType: "virtual-machine", SupportsSpot: true},
		{GPUType: "h100", GPUCount: 16, Region: "uk-southeast-3", MachineType: "bare-metal"},
		{GPUType: "h100", GPUCount: 1, Region: "us-east-1", MachineType: "virtual-machine"},
	}
	for _, tc := range []struct {
		name   string
		filter Filter
		want   []string
	}{
		{"sorts by GPU type, then count", Filter{}, []string{"h100/1", "h100/16", "rtx-6000-pro/8"}},
		{"GPU by case-insensitive substring", Filter{GPU: "RTX"}, []string{"rtx-6000-pro/8"}},
		{"region exactly", Filter{Region: "us-east-1"}, []string{"h100/1"}},
		{"region is not a prefix match", Filter{Region: "us-east"}, []string{}},
		{"exact count", Filter{Count: 8}, []string{"rtx-6000-pro/8"}},
		{"minimum count", Filter{MinCount: 8}, []string{"h100/16", "rtx-6000-pro/8"}},
		{"machine type", Filter{MachineType: "bare-metal"}, []string{"h100/16"}},
		{"spot only", Filter{SpotOnly: true}, []string{"rtx-6000-pro/8"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := []string{}
			for _, o := range tc.filter.Apply(options) {
				got = append(got, o.GPUType+"/"+strings.Split(o.Key(), "|")[1])
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("Apply() = %v, want %v", got, tc.want)
			}
		})
	}
}

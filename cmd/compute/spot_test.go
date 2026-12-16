package compute

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"

	"github.com/HyperbolicLabs/hb/internal/config"
)

// spotOption adds spot fields as raw JSON until hyperbolic-go#34 models them.
func spotOption(t *testing.T, vm hyperbolic.VirtualMachineOption, spotCents float64, spotAvailable int, spotOnly bool) hyperbolic.RentalOption {
	t.Helper()
	data, err := json.Marshal(hyperbolictest.VirtualMachineOption(vm))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	fields["supportsSpot"] = true
	fields["spotOnly"] = spotOnly
	fields["spotCostPerHourCents"] = spotCents
	fields["spotAvailable"] = spotAvailable
	fields["spotNoticeSeconds"] = 300
	if data, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	var option hyperbolic.RentalOption
	if err := option.UnmarshalJSON(data); err != nil {
		t.Fatal(err)
	}
	return option
}

// recordTerms records the termType of each create; the fake keeps no bodies.
func recordTerms(t *testing.T, srv *hyperbolictest.Server) func() []string {
	t.Helper()
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var terms []string
	forward := httputil.NewSingleHostReverseProxy(target)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == hyperbolictest.PathRentals {
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			var req struct {
				TermType string `json:"termType"`
			}
			_ = json.Unmarshal(body, &req)
			mu.Lock()
			terms = append(terms, req.TermType)
			mu.Unlock()
		}
		forward.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	t.Setenv(config.EnvAPIURL, proxy.URL)
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), terms...)
	}
}

func TestRentSpotRentsTheCheapestSpotOption(t *testing.T) {
	srv := newRentalServer(t)
	srv.SetRentalOptions(
		hyperbolictest.VirtualMachineOption(hyperbolic.VirtualMachineOption{Enabled: true, CostPerHourCents: 200, Region: "us-central-1", GPUType: "h100", GPUCount: 1}),
		spotOption(t, hyperbolic.VirtualMachineOption{Enabled: true, CostPerHourCents: 250, Region: "us-east-1", GPUType: "h100", GPUCount: 1}, 90, 0, true),
		spotOption(t, hyperbolic.VirtualMachineOption{Enabled: true, CostPerHourCents: 300, Region: "ca-east-1", GPUType: "h100", GPUCount: 1}, 150, 4, false),
	)
	terms := recordTerms(t, srv)

	got := runCompute(context.Background(), fastRent(), "h100", "--yes", "--spot")
	if got.err != nil {
		t.Fatalf("rent --spot = %v; stderr %s", got.err, got.stderr)
	}
	if r := onlyRental(t, srv); r.Region != "ca-east-1" {
		t.Errorf("rented in %s, want ca-east-1", r.Region)
	}
	if got := terms(); len(got) != 1 || got[0] != "spot" {
		t.Errorf("termType sent = %q, want [spot]", got)
	}
	for _, want := range []string{"on spot · $1.50/hr total", "Spot machines can be taken back with 5m0s notice"} {
		if !strings.Contains(got.stderr, want) {
			t.Errorf("stderr %q does not contain %q", got.stderr, want)
		}
	}
}

func TestRentWithoutSpotSendsOnDemand(t *testing.T) {
	srv := newRentalServer(t)
	terms := recordTerms(t, srv)
	if got := runCompute(context.Background(), fastRent(), "h100", "--yes"); got.err != nil {
		t.Fatal(got.err)
	}
	if got := terms(); len(got) != 1 || got[0] != string(hyperbolic.TermTypeOnDemand) {
		t.Errorf("termType sent = %q, want [on-demand]", got)
	}
}

func TestRentSpotWithNoCapacityRentsNothing(t *testing.T) {
	srv := newRentalServer(t)
	got := runCompute(context.Background(), fastRent(), "h100", "--yes", "--spot")
	if got.err == nil || !strings.Contains(got.err.Error(), "is available on spot") {
		t.Fatalf("rent --spot = %v", got.err)
	}
	if n := srv.Requests(http.MethodPost, hyperbolictest.PathRentals); n != 0 {
		t.Errorf("create requests = %d, want 0", n)
	}
}

func TestRentSpotExplainsARefusal(t *testing.T) {
	srv := newRentalServer(t)
	srv.SetRentalOptions(spotOption(t, hyperbolic.VirtualMachineOption{Enabled: true, CostPerHourCents: 300, Region: "us-central-1", GPUType: "h100", GPUCount: 1}, 150, 4, false))
	srv.InjectFault(hyperbolictest.Fault{Method: http.MethodPost, Path: hyperbolictest.PathRentals, Status: http.StatusBadRequest, Code: "SPOT_RENTAL_UNAVAILABLE"})
	got := runCompute(context.Background(), fastRent(), "h100", "--yes", "--spot")
	if got.err == nil || !strings.Contains(got.err.Error(), "spot request refused; run `hb compute discover h100 --count 1 --spot`") {
		t.Fatalf("rent --spot = %v", got.err)
	}
	if n := srv.Requests(http.MethodPost, hyperbolictest.PathRentals); n != 1 {
		t.Errorf("create requests = %d, want 1", n)
	}
}

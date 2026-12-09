package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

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
	const body = `[{"enabled":true,"costPerHourCents":349,"region":"us-east-1","gpuType":"h100","gpuCount":1,"machineType":"virtual-machine","nodes":3}]`
	srv, got := serve(t, http.StatusOK, body)

	options, err := New(srv.URL, "secret").RentalOptions(context.Background())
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
	if ua := got.Header.Get("User-Agent"); ua != userAgent {
		t.Errorf("User-Agent = %q", ua)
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
	if _, err := New(srv.URL, "").RentalOptions(context.Background()); err != nil {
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
		{"rejected key", http.StatusUnauthorized, ``, "secret", "rejected the API key (HTTP 401)"},
		{"refused without key", http.StatusForbidden, ``, "", "returned HTTP 403"},
		{"server error", http.StatusInternalServerError, ``, "", "returned HTTP 500"},
		{"not a list", http.StatusOK, `{"nope":true}`, "", "does not understand"},
		{"not rental options", http.StatusOK, `[{"nope":true}]`, "", "does not understand"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := serve(t, tc.status, tc.body)
			_, err := New(srv.URL, tc.key).RentalOptions(context.Background())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestRentalOptionsUnreachable(t *testing.T) {
	srv, _ := serve(t, http.StatusOK, `[]`)
	srv.Close()
	_, err := New(srv.URL, "").RentalOptions(context.Background())
	if err == nil || !strings.Contains(err.Error(), "could not reach "+srv.URL) {
		t.Errorf("error = %v", err)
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

func TestFilterApply(t *testing.T) {
	options := []RentalOption{
		{GPUType: "rtx-6000-pro", GPUCount: 8, Region: "us-east-4", SupportsSpot: true},
		{GPUType: "h100", GPUCount: 16, Region: "uk-southeast-3"},
		{GPUType: "h100", GPUCount: 1, Region: "us-east-1"},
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
		{"minimum count", Filter{MinCount: 8}, []string{"h100/16", "rtx-6000-pro/8"}},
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

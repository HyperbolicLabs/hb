package status

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
	"github.com/oapi-codegen/nullable"

	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/rentalcmd/rentaltest"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

func TestStatusListsAllActivePages(t *testing.T) {
	url := rentaltest.NewReadAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != hyperbolictest.PathActiveRentals {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		switch r.URL.Query().Get("page") {
		case "1":
			_, _ = fmt.Fprint(w, `{"totalPages":2,"items":[{"rentalId":"r_first","status":"Pending","gpuCount":1,"gpuType":"h100","region":"us-central-1","currentTerm":{"termType":"on-demand","costPerHour":275}}]}`)
		case "2":
			_, _ = fmt.Fprint(w, `{"totalPages":2,"items":[{"rentalId":"r_second","status":"Running","spotInterruptAt":"2026-12-10T15:04:00Z","currentTerm":{"termType":"spot","costPerHour":105,"futureTermField":true}}]}`)
		default:
			t.Errorf("unexpected page: %s", r.URL.RawQuery)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	got := rentaltest.Run(t.Context(), NewStatusCmd(), "--api-url", url)
	if got.Err != nil {
		t.Fatal(got.Err)
	}
	for _, want := range []string{"r_first", "Pending", "$2.75", "r_second", "interrupted at", "spot", "$1.05"} {
		if !strings.Contains(got.Stdout, want) {
			t.Errorf("status lacks %q:\n%s", want, got.Stdout)
		}
	}
	got = rentaltest.Run(t.Context(), NewStatusCmd(), "--api-url", url, "--output", "json")
	var listed []struct {
		ID   string         `json:"rentalId"`
		Term map[string]any `json:"currentTerm"`
	}
	if err := json.Unmarshal([]byte(got.Stdout), &listed); got.Err != nil || err != nil || len(listed) != 2 || listed[1].ID != "r_second" || listed[1].Term["futureTermField"] != true {
		t.Fatalf("status --output json = %+v, decode error %v", got, err)
	}
}

func TestStatusListsNoActiveRentals(t *testing.T) {
	srv := rentaltest.NewServer(t)
	got := rentaltest.Run(t.Context(), NewStatusCmd(), "--api-url", srv.URL)
	if got.Err != nil || got.Stdout != "No active rentals.\n" || !strings.Contains(got.Stderr, "hb gpus") {
		t.Fatalf("empty status = %+v", got)
	}
	got = rentaltest.Run(t.Context(), NewStatusCmd(), "--api-url", srv.URL, "--json")
	if got.Err != nil || strings.TrimSpace(got.Stdout) != "[]" || got.Stderr != "" {
		t.Fatalf("empty status --json = %+v", got)
	}
}

func TestStatusInspectsActiveAndEndedRentals(t *testing.T) {
	url := rentaltest.NewReadAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/on-demand/rental" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		switch r.URL.Query().Get("rentalId") {
		case "r_live":
			_, _ = fmt.Fprint(w, `{"state":"active","futureLookupField":true,"rental":{
				"rentalId":"r_live","label":"training - full label, not truncated","status":"Running","region":"us-central-1",
				"gpuCount":4,"gpuType":"h100","currentTerm":{"termType":"spot","costPerHour":480},"spotInterruptAt":"2026-12-10T15:04:00Z",
				"nodes":[{"gpuCount":2,"ramGb":64,"storageGb":1024},{"gpuCount":2,"ramGb":64,"storageGb":1024}],
				"sshEndpoints":[{"user":"ubuntu","host":"203.0.113.10","port":22},{"user":"root","host":"2001:db8::1","port":2222}]}}`)
		case "r_ended":
			_, _ = fmt.Fprint(w, `{"state":"terminated","rental":{"rentalId":"r_ended","label":"training done","status":"Terminated","region":"us-central-1","totalCost":12345,"terminatedAt":"2026-12-11T10:00:00Z"}}`)
		case "r_unknown":
			_, _ = fmt.Fprint(w, `null`)
		default:
			t.Errorf("unexpected ID: %s", r.URL.RawQuery)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	got := rentaltest.Run(t.Context(), NewStatusCmd(), "r_live", "--api-url", url)
	if got.Err != nil {
		t.Fatal(got.Err)
	}
	for _, want := range []string{"r_live", "training - full label, not truncated", "us-central-1", "State: Running", "Term: spot", "Rate: $4.80/hr", "Spot interruption scheduled: 2026-12-10T15:04:00Z", "Nodes: 2", "Node 1: 2 GPU(s), 64 GB RAM", "Node 0: ubuntu@203.0.113.10:22", "Node 1: root@[2001:db8::1]:2222"} {
		if !strings.Contains(got.Stdout, want) {
			t.Errorf("status r_live lacks %q:\n%s", want, got.Stdout)
		}
	}
	if !strings.Contains(got.Stderr, "hb ssh r_live") || !strings.Contains(got.Stderr, "hb terminate r_live") || strings.Contains(got.Stdout, "hb ssh") {
		t.Errorf("expected next commands only on stderr: %+v", got)
	}
	got = rentaltest.Run(t.Context(), NewStatusCmd(), "r_ended", "--api-url", url)
	if got.Err != nil || !strings.Contains(got.Stdout, "State: Terminated (ended)") || !strings.Contains(got.Stdout, "Ended at: 2026-12-11T10:00:00Z") || strings.Contains(got.Stdout, "12345") || strings.Contains(got.Stderr, "hb ssh") {
		t.Fatalf("status r_ended = %+v", got)
	}
	got = rentaltest.Run(t.Context(), NewStatusCmd(), "r_unknown", "--api-url", url)
	if !hyperbolic.IsNotFound(got.Err) || !strings.Contains(got.Err.Error(), "hb status") || got.Stdout != "" {
		t.Fatalf("status r_unknown = %+v", got)
	}
	for _, tc := range []struct{ id, state, raw string }{
		{"r_live", "active", `"futureLookupField": true`},
		{"r_ended", "terminated", `"totalCost": 12345`},
	} {
		got = rentaltest.Run(t.Context(), NewStatusCmd(), tc.id, "--api-url", url, "--json")
		var lookup hyperbolic.RentalLookup
		decodeErr := json.Unmarshal([]byte(got.Stdout), &lookup)
		state, stateErr := lookup.Discriminator()
		if got.Err != nil || got.Stderr != "" || decodeErr != nil || stateErr != nil || state != tc.state || !strings.Contains(got.Stdout, tc.raw) {
			t.Errorf("status %s --json = %+v (decode %v, state %q, state error %v)", tc.id, got, decodeErr, state, stateErr)
		}
	}
}

func TestStatusRejectsInvalidInputBeforeFetching(t *testing.T) {
	var calls atomic.Int32
	url := rentaltest.NewReadAPI(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	for _, args := range [][]string{{""}, {"training label"}, {"r_live\n"}, {"r_a", "r_b"}, {"--output", "ndjson"}} {
		got := rentaltest.Run(t.Context(), NewStatusCmd(), append(args, "--api-url", url)...)
		if got.Err == nil || got.Stdout != "" || calls.Load() != 0 {
			t.Errorf("hb status %q = %+v, calls %d", args, got, calls.Load())
		}
	}
}

func TestStatusTable(t *testing.T) {
	srv := rentaltest.NewServer(t)
	got := rentaltest.Run(t.Context(), NewStatusCmd())
	if got.Err != nil || !strings.Contains(got.Stdout, "No active rentals") {
		t.Fatalf("empty status = %+v", got)
	}

	id := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning)
	got = rentaltest.Run(t.Context(), NewStatusCmd())
	if got.Err != nil {
		t.Fatal(got.Err)
	}
	for _, want := range []string{"ID", id, "notebook", "1x h100", "Running", "on-demand", "$2.75", "us-central-1", "ubuntu@203.0.113.10"} {
		if !strings.Contains(got.Stdout, want) {
			t.Errorf("status output does not contain %q:\n%s", want, got.Stdout)
		}
	}

	got = rentaltest.Run(t.Context(), NewStatusCmd(), "--json")
	var listed []map[string]any
	if err := json.Unmarshal([]byte(got.Stdout), &listed); err != nil || len(listed) != 1 || listed[0]["rentalId"] != id {
		t.Fatalf("status --json = %s (%v)", got.Stdout, err)
	}
	if _, ok := listed[0]["sshEndpoints"]; !ok {
		t.Errorf("status --json lost sshEndpoints: %s", got.Stdout)
	}
}

func TestStatusRejectedKeyIsExplained(t *testing.T) {
	rentaltest.NewServer(t)
	t.Setenv(config.EnvAPIKey, "sk_wrong")
	got := rentaltest.Run(t.Context(), NewStatusCmd())
	if got.Err == nil || !strings.Contains(got.Err.Error(), "run `hb account key`") {
		t.Fatalf("error = %v", got.Err)
	}
}

func TestStatusCellShowsOnlyARealSpotInterruption(t *testing.T) {
	r := hyperbolic.RentalWithStatus{Status: hyperbolic.RentalStatusRunning}
	r.SpotInterruptAt = nullable.NewNullableWithValue(time.Time{})
	if got := statusCell(r); got.Text != "Running" || got.Tone != ui.Good {
		t.Errorf("zero interrupt time = %+v, want plain Running", got)
	}
	r.SpotInterruptAt = nullable.NewNullableWithValue(time.Date(2026, 12, 10, 15, 4, 0, 0, time.UTC))
	if got := statusCell(r); got.Text != "Running, interrupted at 3:04PM UTC" || got.Tone != ui.Warn {
		t.Errorf("scheduled interrupt = %+v", got)
	}
	r.SpotInterruptAt.SetNull()
	if got := statusCell(r); got.Text != "Running" {
		t.Errorf("null interrupt time = %+v", got)
	}
}

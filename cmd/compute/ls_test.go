package compute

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
	"github.com/naja-go/naja"
	"github.com/oapi-codegen/nullable"

	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

func TestLsListsAllActivePages(t *testing.T) {
	url := newReadAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != hyperbolictest.PathActiveRentals {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Has("termType") {
			t.Errorf("unfiltered ls sent a term filter: %s", r.URL.RawQuery)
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
	got := runCompute(t.Context(), NewLsCmd(), "--api-url", url)
	if got.err != nil {
		t.Fatal(got.err)
	}
	for _, want := range []string{"r_first", "Pending", "$2.75", "r_second", "spot interruption scheduled for 2026-12-10T15:04:00Z", "spot", "$1.05"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("ls lacks %q:\n%s", want, got.stdout)
		}
	}
	got = runCompute(t.Context(), NewLsCmd(), "--api-url", url, "--output", "json")
	var listed []struct {
		ID   string         `json:"rentalId"`
		Term map[string]any `json:"currentTerm"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &listed); got.err != nil || err != nil || len(listed) != 2 || listed[1].ID != "r_second" || listed[1].Term["futureTermField"] != true {
		t.Fatalf("ls --output json = %+v, decode error %v", got, err)
	}
}

func TestLsSpotFiltersEveryPage(t *testing.T) {
	var calls atomic.Int32
	url := newReadAPI(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch calls.Add(1) {
		case 1, 2:
			if q.Get("termType") != "spot" {
				t.Errorf("missing spot filter: %s", q.Encode())
			}
			switch q.Get("page") {
			case "1":
				_, _ = fmt.Fprint(w, `{"totalPages":2,"items":[{"rentalId":"r_spot_1"}]}`)
			case "2":
				_, _ = fmt.Fprint(w, `{"totalPages":2,"items":[{"rentalId":"r_spot_2"}]}`)
			default:
				t.Errorf("unexpected page: %s", q.Encode())
				w.WriteHeader(http.StatusBadRequest)
			}
		case 3:
			if q.Has("termType") || q.Get("page") != "1" {
				t.Errorf("unexpected query on unfiltered rerun: %s", q.Encode())
			}
			_, _ = fmt.Fprint(w, `{"totalPages":1,"items":[]}`)
		default:
			t.Error("unexpected additional request")
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	cmd := NewLsCmd()
	got := runCompute(t.Context(), cmd, "--api-url", url, "--spot", "--json")
	var machines []hyperbolic.RentalWithStatus
	if err := json.Unmarshal([]byte(got.stdout), &machines); err != nil || got.err != nil || got.stderr != "" || calls.Load() != 2 || len(machines) != 2 || machines[0].RentalID != "r_spot_1" || machines[1].RentalID != "r_spot_2" {
		t.Fatalf("ls --spot --json = %+v (decode: %v, %d calls)", got, err, calls.Load())
	}
	got = runCompute(t.Context(), cmd, "--api-url", url, "--json")
	if got.err != nil || got.stdout != "[]\n" || calls.Load() != 3 {
		t.Fatalf("unfiltered ls --json = %+v (%d calls)", got, calls.Load())
	}
}

func TestLsListsNoActiveMachines(t *testing.T) {
	srv := newRentalServer(t)
	got := runCompute(t.Context(), NewLsCmd(), "--api-url", srv.URL)
	if got.err != nil || got.stdout != "No active machines.\n" || !strings.Contains(got.stderr, "hb compute discover") {
		t.Fatalf("empty ls = %+v", got)
	}
	got = runCompute(t.Context(), NewLsCmd(), "--api-url", srv.URL, "--json")
	if got.err != nil || strings.TrimSpace(got.stdout) != "[]" || got.stderr != "" {
		t.Fatalf("empty ls --json = %+v", got)
	}
}

func TestLsListAlias(t *testing.T) {
	srv := newRentalServer(t)
	parent := &naja.Command{Use: "compute"}
	parent.AddCommand(NewLsCmd())
	got := runCompute(t.Context(), parent, "list", "--api-url", srv.URL, "--json")
	if got.err != nil || strings.TrimSpace(got.stdout) != "[]" || got.stderr != "" {
		t.Fatalf("compute list --json = %+v", got)
	}
}

func TestLsRejectsInvalidInputBeforeFetching(t *testing.T) {
	var calls atomic.Int32
	url := newReadAPI(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	for _, args := range [][]string{{"r_live"}, {"--output", "ndjson"}} {
		got := runCompute(t.Context(), NewLsCmd(), append(args, "--api-url", url)...)
		if got.err == nil || got.stdout != "" || calls.Load() != 0 {
			t.Errorf("hb compute ls %q = %+v, calls %d", args, got, calls.Load())
		}
	}
}

func TestComputeMachineIDCompletion(t *testing.T) {
	var calls atomic.Int32
	url := newReadAPI(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != hyperbolictest.PathActiveRentals {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{"totalPages":1,"items":[{"rentalId":"r_live"},{"rentalId":"r_live;invalid"},{"rentalId":"r_other"}]}`)
	})
	for _, tc := range []struct {
		verb    string
		wantIDs bool
	}{
		{"ls", false}, {"list", false}, {"show", true}, {"wait", true}, {"terminate", true},
	} {
		t.Run(tc.verb, func(t *testing.T) {
			parent := &naja.Command{Use: "compute"}
			parent.AddCommand(NewLsCmd(), NewShowCmd(), NewWaitCmd(), NewTerminateCmd())
			parent.SetIn(forbiddenInput{t: t})
			before := calls.Load()
			got := runCompute(t.Context(), parent, "__complete", tc.verb, "--api-url", url, "r_l")
			if got.err != nil {
				t.Fatal(got.err)
			}
			if tc.wantIDs {
				if got.stdout != "r_live\n:4\n" || calls.Load() != before+1 {
					t.Errorf("completion = %+v, requests = %d, want r_live and one request", got, calls.Load()-before)
				}
			} else if strings.Contains(got.stdout, "r_live") || calls.Load() != before {
				t.Errorf("completion = %+v, requests = %d, want no IDs or requests", got, calls.Load()-before)
			}
		})
	}
}

func TestLsMachineTable(t *testing.T) {
	srv := newRentalServer(t)
	got := runCompute(t.Context(), NewLsCmd())
	if got.err != nil || !strings.Contains(got.stdout, "No active machines") {
		t.Fatalf("empty ls = %+v", got)
	}

	id := seedRental(t, srv, hyperbolic.RentalStatusRunning)
	got = runCompute(t.Context(), NewLsCmd())
	if got.err != nil {
		t.Fatal(got.err)
	}
	for _, want := range []string{"ID", id, "notebook", "1x h100", "Running", "on-demand", "$2.75", "us-central-1", "ubuntu@203.0.113.10"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("ls output does not contain %q:\n%s", want, got.stdout)
		}
	}

	got = runCompute(t.Context(), NewLsCmd(), "--json")
	var listed []map[string]any
	if err := json.Unmarshal([]byte(got.stdout), &listed); err != nil || len(listed) != 1 || listed[0]["rentalId"] != id {
		t.Fatalf("ls --json = %s (%v)", got.stdout, err)
	}
	if _, ok := listed[0]["sshEndpoints"]; !ok {
		t.Errorf("ls --json lost sshEndpoints: %s", got.stdout)
	}
}

func TestLsRejectedKeyIsExplained(t *testing.T) {
	newRentalServer(t)
	t.Setenv(config.EnvAPIKey, "sk_wrong")
	got := runCompute(t.Context(), NewLsCmd())
	if got.err == nil || !strings.Contains(got.err.Error(), "run `hb account key`") {
		t.Fatalf("error = %v", got.err)
	}
}

func TestLsStatusCellShowsOnlyARealSpotInterruption(t *testing.T) {
	r := hyperbolic.RentalWithStatus{Status: hyperbolic.RentalStatusRunning}
	r.SpotInterruptAt = nullable.NewNullableWithValue(time.Time{})
	if got := statusCell(r); got.Text != "Running" || got.Tone != ui.Good {
		t.Errorf("zero interrupt time = %+v, want plain Running", got)
	}
	r.SpotInterruptAt = nullable.NewNullableWithValue(time.Date(2026, 12, 10, 15, 4, 0, 0, time.UTC))
	if got := statusCell(r); got.Text != "Running, spot interruption scheduled for 2026-12-10T15:04:00Z" || got.Tone != ui.Warn {
		t.Errorf("scheduled interrupt = %+v", got)
	}
	r.SpotInterruptAt.SetNull()
	if got := statusCell(r); got.Text != "Running" {
		t.Errorf("null interrupt time = %+v", got)
	}
}

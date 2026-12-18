package compute

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
)

func TestShowInspectsActiveAndEndedMachines(t *testing.T) {
	url := newReadAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/on-demand/rental" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		switch r.URL.Query().Get("rentalId") {
		case "r_live":
			_, _ = fmt.Fprint(w, `{"state":"active","futureLookupField":true,"rental":{
				"rentalId":"r_live","label":"training - full label, not truncated","status":"Running","region":"us-central-1",
				"gpuCount":4,"gpuType":"h100","currentTerm":{"termType":"spot","costPerHour":480},"spotInterruptAt":"2026-12-10T15:04:00Z",
				"spotNoticeSeconds":300,"connectionType":"ethernet","ethernetVariant":"shared",
				"nodes":[{"gpuCount":2,"ramGb":64,"storageGb":1024,"scratchMountPath":"/mnt/scratch"},{"gpuCount":2,"ramGb":64,"storageGb":1024}],
				"sshEndpoints":[{"user":"ubuntu","host":"203.0.113.10","port":22,"hostname":"spot-node.example"},{"user":"root","host":"2001:db8::1","port":2222,"hostname":null}]}}`)
		case "r_ended":
			_, _ = fmt.Fprint(w, `{"state":"terminated","rental":{"rentalId":"r_ended","label":"training done","status":"Terminated","region":"us-central-1","totalCost":12345,"terminatedAt":"2026-12-11T10:00:00Z",
				"currentTerm":{"termType":"spot"},"spotInterruption":{"interruptAt":"2026-12-11T09:59:45Z","interruptedAt":"2026-12-11T10:00:00Z","futureDetail":true}}}`)
		case "r_unknown":
			_, _ = fmt.Fprint(w, `null`)
		default:
			t.Errorf("unexpected ID: %s", r.URL.RawQuery)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	got := runCompute(t.Context(), NewShowCmd(), "r_live", "--api-url", url)
	if got.err != nil {
		t.Fatal(got.err)
	}
	for _, want := range []string{"r_live", "training - full label, not truncated", "us-central-1", "State: Running", "Term: spot", "Rate: $4.80/hr", "Spot interruption scheduled: 2026-12-10T15:04:00Z", "Spot notice promised: 5m0s", "Network: ethernet (shared)", "Nodes: 2", "1024 GB storage (local scratch: /mnt/scratch)", "Node 1: 2 GPU(s), 64 GB RAM", "Node 0: ubuntu@203.0.113.10:22 (DNS: spot-node.example)", "Node 1: root@[2001:db8::1]:2222\n"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("show r_live lacks %q:\n%s", want, got.stdout)
		}
	}
	if !strings.Contains(got.stderr, "hb compute ssh r_live") || !strings.Contains(got.stderr, "hb compute terminate r_live") || strings.Contains(got.stdout, "hb compute ssh") {
		t.Errorf("expected next commands only on stderr: %+v", got)
	}
	got = runCompute(t.Context(), NewShowCmd(), "r_ended", "--api-url", url)
	for _, want := range []string{"State: Terminated (ended)", "Ended at: 2026-12-11T10:00:00Z", "Spot interruption scheduled for: 2026-12-11T09:59:45Z", "Spot interruption occurred at: 2026-12-11T10:00:00Z"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("show r_ended lacks %q:\n%s", want, got.stdout)
		}
	}
	if got.err != nil || strings.Contains(got.stdout, "12345") || !strings.Contains(got.stderr, "hb compute history") || strings.Contains(got.stderr, "hb compute ssh") {
		t.Fatalf("show r_ended = %+v", got)
	}
	got = runCompute(t.Context(), NewShowCmd(), "r_unknown", "--api-url", url)
	if !hyperbolic.IsNotFound(got.err) || !strings.Contains(got.err.Error(), "r_unknown") || got.stdout != "" {
		t.Fatalf("show r_unknown = %+v", got)
	}
	for _, tc := range []struct{ id, state, raw string }{
		{"r_live", "active", `"futureLookupField": true`},
		{"r_ended", "terminated", `"futureDetail": true`},
	} {
		got = runCompute(t.Context(), NewShowCmd(), tc.id, "--api-url", url, "--json")
		var lookup hyperbolic.RentalLookup
		decodeErr := json.Unmarshal([]byte(got.stdout), &lookup)
		state, stateErr := lookup.Discriminator()
		if got.err != nil || got.stderr != "" || decodeErr != nil || stateErr != nil || state != tc.state || !strings.Contains(got.stdout, tc.raw) {
			t.Errorf("show %s --json = %+v (decode %v, state %q, state error %v)", tc.id, got, decodeErr, state, stateErr)
		}
	}
}

func TestShowDoesNotInferActualSpotInterruptions(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		scheduled   bool
	}{
		{"old record", "", false},
		{"manually ended", `,"spotInterruption":null`, false},
		{"scheduled only", `,"spotInterruption":{"interruptAt":"2026-12-11T09:59:45Z","interruptedAt":null}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var r hyperbolic.TerminatedRental
			raw := `{"currentTerm":{"termType":"spot"},"terminatedAt":"2026-12-11T10:00:00Z","terminationReason":"test reason"` + tc.extra + `}`
			if err := json.Unmarshal([]byte(raw), &r); err != nil {
				t.Fatal(err)
			}
			got := endedMachineDetails(r, "r_ended")
			if strings.Contains(got, "Spot interruption occurred") || strings.Contains(got, "Spot interruption scheduled") != tc.scheduled || !strings.Contains(got, "Reason: test reason") {
				t.Errorf("unexpected spot interruption details:\n%s", got)
			}
		})
	}
}

func TestShowDistinguishesMissingNoticeFromZero(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`{}`, false},
		{`{"spotNoticeSeconds":null}`, false},
		{`{"spotNoticeSeconds":0}`, true},
	} {
		var r hyperbolic.RentalWithStatus
		if err := json.Unmarshal([]byte(tc.raw), &r); err != nil {
			t.Fatal(err)
		}
		got, _ := activeMachineDetails(r, "r_live")
		if strings.Contains(got, "Spot notice promised: 0s") != tc.want {
			t.Errorf("unexpected spot notice for %s:\n%s", tc.raw, got)
		}
	}
}

func TestShowRejectsInvalidInputBeforeFetching(t *testing.T) {
	var calls atomic.Int32
	url := newReadAPI(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	for _, args := range [][]string{nil, {""}, {"training label"}, {"r_live\n"}, {"r_a", "r_b"}, {"r_live", "--output", "ndjson"}} {
		got := runCompute(t.Context(), NewShowCmd(), append(args, "--api-url", url)...)
		if got.err == nil || got.stdout != "" || calls.Load() != 0 {
			t.Errorf("hb compute show %q = %+v, calls %d", args, got, calls.Load())
		}
	}
}

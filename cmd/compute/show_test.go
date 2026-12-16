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
	got := runCompute(t.Context(), NewShowCmd(), "r_live", "--api-url", url)
	if got.err != nil {
		t.Fatal(got.err)
	}
	for _, want := range []string{"r_live", "training - full label, not truncated", "us-central-1", "State: Running", "Term: spot", "Rate: $4.80/hr", "Spot interruption scheduled: 2026-12-10T15:04:00Z", "Nodes: 2", "Node 1: 2 GPU(s), 64 GB RAM", "Node 0: ubuntu@203.0.113.10:22", "Node 1: root@[2001:db8::1]:2222"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("show r_live lacks %q:\n%s", want, got.stdout)
		}
	}
	if !strings.Contains(got.stderr, "hb compute ssh r_live") || !strings.Contains(got.stderr, "hb compute terminate r_live") || strings.Contains(got.stdout, "hb compute ssh") {
		t.Errorf("expected next commands only on stderr: %+v", got)
	}
	got = runCompute(t.Context(), NewShowCmd(), "r_ended", "--api-url", url)
	if got.err != nil || !strings.Contains(got.stdout, "State: Terminated (ended)") || !strings.Contains(got.stdout, "Ended at: 2026-12-11T10:00:00Z") || strings.Contains(got.stdout, "12345") || !strings.Contains(got.stderr, "hb compute ls") || strings.Contains(got.stderr, "hb compute ssh") {
		t.Fatalf("show r_ended = %+v", got)
	}
	got = runCompute(t.Context(), NewShowCmd(), "r_unknown", "--api-url", url)
	if !hyperbolic.IsNotFound(got.err) || !strings.Contains(got.err.Error(), "r_unknown") || got.stdout != "" {
		t.Fatalf("show r_unknown = %+v", got)
	}
	for _, tc := range []struct{ id, state, raw string }{
		{"r_live", "active", `"futureLookupField": true`},
		{"r_ended", "terminated", `"totalCost": 12345`},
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

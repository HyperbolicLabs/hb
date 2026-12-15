package rentals

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/config"
)

func statusWaitAPI(t *testing.T, serve http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected request: %s %s (authorization present: %v)", r.Method, r.URL, r.Header.Get("Authorization") != "")
		}
		w.Header().Set("Content-Type", "application/json")
		serve(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIURL, srv.URL)
	t.Setenv(config.EnvAPIKey, "test-key")
	return srv.URL
}

func TestStatusListsAllActivePages(t *testing.T) {
	url := statusWaitAPI(t, func(w http.ResponseWriter, r *http.Request) {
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
	got := run(t.Context(), NewStatusCmd(), "--api-url", url)
	if got.err != nil {
		t.Fatal(got.err)
	}
	for _, want := range []string{"r_first", "Pending", "$2.75", "r_second", "interrupted at", "spot", "$1.05"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("status lacks %q:\n%s", want, got.stdout)
		}
	}
	got = run(t.Context(), NewStatusCmd(), "--api-url", url, "--output", "json")
	var listed []struct {
		ID   string         `json:"rentalId"`
		Term map[string]any `json:"currentTerm"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &listed); got.err != nil || err != nil || len(listed) != 2 || listed[1].ID != "r_second" || listed[1].Term["futureTermField"] != true {
		t.Fatalf("status --output json = %+v, decode error %v", got, err)
	}
}

func TestStatusListsNoActiveRentals(t *testing.T) {
	srv := newServer(t)
	got := run(t.Context(), NewStatusCmd(), "--api-url", srv.URL)
	if got.err != nil || got.stdout != "No active rentals.\n" || !strings.Contains(got.stderr, "hb gpus") {
		t.Fatalf("empty status = %+v", got)
	}
	got = run(t.Context(), NewStatusCmd(), "--api-url", srv.URL, "--json")
	if got.err != nil || strings.TrimSpace(got.stdout) != "[]" || got.stderr != "" {
		t.Fatalf("empty status --json = %+v", got)
	}
}

func TestStatusInspectsActiveAndEndedRentals(t *testing.T) {
	url := statusWaitAPI(t, func(w http.ResponseWriter, r *http.Request) {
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
	got := run(t.Context(), NewStatusCmd(), "r_live", "--api-url", url)
	if got.err != nil {
		t.Fatal(got.err)
	}
	for _, want := range []string{"r_live", "training - full label, not truncated", "us-central-1", "State: Running", "Term: spot", "Rate: $4.80/hr", "Spot interruption scheduled: 2026-12-10T15:04:00Z", "Nodes: 2", "Node 1: 2 GPU(s), 64 GB RAM", "Node 0: ubuntu@203.0.113.10:22", "Node 1: root@[2001:db8::1]:2222"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("status r_live lacks %q:\n%s", want, got.stdout)
		}
	}
	if !strings.Contains(got.stderr, "hb ssh r_live") || !strings.Contains(got.stderr, "hb terminate r_live") || strings.Contains(got.stdout, "hb ssh") {
		t.Errorf("expected next commands only on stderr: %+v", got)
	}
	got = run(t.Context(), NewStatusCmd(), "r_ended", "--api-url", url)
	if got.err != nil || !strings.Contains(got.stdout, "State: Terminated (ended)") || !strings.Contains(got.stdout, "Ended at: 2026-12-11T10:00:00Z") || strings.Contains(got.stdout, "12345") || strings.Contains(got.stderr, "hb ssh") {
		t.Fatalf("status r_ended = %+v", got)
	}
	got = run(t.Context(), NewStatusCmd(), "r_unknown", "--api-url", url)
	if !hyperbolic.IsNotFound(got.err) || !strings.Contains(got.err.Error(), "hb status") || got.stdout != "" {
		t.Fatalf("status r_unknown = %+v", got)
	}
	for _, tc := range []struct{ id, state, raw string }{
		{"r_live", "active", `"futureLookupField": true`},
		{"r_ended", "terminated", `"totalCost": 12345`},
	} {
		got = run(t.Context(), NewStatusCmd(), tc.id, "--api-url", url, "--json")
		var lookup hyperbolic.RentalLookup
		decodeErr := json.Unmarshal([]byte(got.stdout), &lookup)
		state, stateErr := lookup.Discriminator()
		if got.err != nil || got.stderr != "" || decodeErr != nil || stateErr != nil || state != tc.state || !strings.Contains(got.stdout, tc.raw) {
			t.Errorf("status %s --json = %+v (decode %v, state %q, state error %v)", tc.id, got, decodeErr, state, stateErr)
		}
	}
}

func TestStatusAndWaitPreparationRejectsUnsafeURLWithoutFetching(t *testing.T) {
	var calls atomic.Int32
	statusWaitAPI(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	for _, tc := range []struct {
		name string
		cmd  *naja.Command
		args []string
	}{
		{"status list", NewStatusCmd(), nil},
		{"status detail", NewStatusCmd(), []string{"r_live"}},
		{"wait", NewWaitCmd(), []string{"r_live"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			reader := &noRentalInput{t: t}
			tc.cmd.SetIn(reader)
			tc.cmd.SetOut(&stdout)
			tc.cmd.SetErr(&stderr)
			tc.cmd.SilenceErrors, tc.cmd.SilenceUsage = true, true
			tc.cmd.SetArgs(append(tc.args, "--api-url", "http://remote.example.com"))
			err := tc.cmd.ExecuteContext(t.Context())
			if err == nil || !strings.Contains(err.Error(), "refusing plaintext") || stdout.Len() != 0 || calls.Load() != 0 {
				t.Fatalf("unsafe URL: error %v, stdout %q, calls %d", err, stdout.String(), calls.Load())
			}
		})
	}
}

type noRentalInput struct{ t *testing.T }

func (r *noRentalInput) Read([]byte) (int, error) {
	r.t.Fatal("read stdin before rejecting an unsafe URL")
	return 0, nil
}

func TestStatusRejectsInvalidInputBeforeFetching(t *testing.T) {
	var calls atomic.Int32
	url := statusWaitAPI(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	for _, args := range [][]string{{""}, {"training label"}, {"r_live\n"}, {"r_a", "r_b"}, {"--output", "ndjson"}} {
		got := run(t.Context(), NewStatusCmd(), append(args, "--api-url", url)...)
		if got.err == nil || got.stdout != "" || calls.Load() != 0 {
			t.Errorf("hb status %q = %+v, calls %d", args, got, calls.Load())
		}
	}
}

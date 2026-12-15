package wait

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/rentalcmd"
	"github.com/HyperbolicLabs/hb/internal/rentalcmd/rentaltest"
)

func TestWaitRequiresEveryNodeToAnswerSSH(t *testing.T) {
	var polls atomic.Int32
	url := rentaltest.NewReadAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/on-demand/rental" || r.URL.Query().Get("rentalId") != "r_live" {
			t.Errorf("unexpected request: %s", r.URL)
		}
		const ep0 = `{"user":"ubuntu","host":"203.0.113.10","port":22}`
		const ep1 = `{"user":"ubuntu","host":"203.0.113.11","port":22}`
		state, endpoints := "Running", ep0+","+ep1
		switch polls.Add(1) {
		case 1:
			state = "Pending"
		case 2:
			endpoints = ep0
		}
		_, _ = fmt.Fprintf(w, `{"state":"active","rental":{"rentalId":"r_live","status":%q,"nodes":[{},{}],"sshEndpoints":[%s]}}`, state, endpoints)
	})
	var probes []string
	ready := func(_ context.Context, ep hyperbolic.SSHEndpoint) bool {
		probes = append(probes, ep.Host)
		return len(probes) != 2 // The second node doesn't answer on its first attempt.
	}
	got := rentaltest.Run(t.Context(), newWaitCmd(&waitCommander{probe: rentalcmd.SSHWait{PollInterval: time.Millisecond, Ready: ready}}), "r_live", "--api-url", url, "--timeout", "1s")
	if got.Err != nil || got.Stdout != "r_live\n" || polls.Load() != 4 || strings.Join(probes, ",") != "203.0.113.10,203.0.113.11,203.0.113.10,203.0.113.11" {
		t.Fatalf("wait = %+v, polls %d, probes %v", got, polls.Load(), probes)
	}
	for _, want := range []string{"r_live is Pending", "r_live is Running", "hb ssh r_live", "hb terminate r_live"} {
		if !strings.Contains(got.Stderr, want) {
			t.Errorf("wait stderr lacks %q: %q", want, got.Stderr)
		}
	}

	got = rentaltest.Run(t.Context(), newWaitCmd(&waitCommander{probe: rentalcmd.SSHWait{Ready: ready}}), "r_live", "--api-url", url, "--json")
	var r hyperbolic.RentalWithStatus
	if err := json.Unmarshal([]byte(got.Stdout), &r); got.Err != nil || err != nil || r.RentalID != "r_live" || len(r.SSHEndpoints) != 2 {
		t.Fatalf("wait --json = %+v (decode %v)", got, err)
	}
}

func TestWaitStopsOnPermanentError(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"null", http.StatusOK, `null`, "no rental"},
		{"not found", http.StatusNotFound, `{"code":"RENTAL_NOT_FOUND","message":"not found"}`, "no rental"},
		{"unauthorized", http.StatusUnauthorized, `{"code":"UNAUTHORIZED","message":"invalid key"}`, "API rejected the API key"},
		{"forbidden", http.StatusForbidden, `{"code":"FORBIDDEN","message":"invalid key"}`, "API rejected the API key"},
		{"ended", http.StatusOK, `{"state":"terminated","rental":{"rentalId":"r_live"}}`, "ended before it accepted SSH"},
		{"failed", http.StatusOK, `{"state":"active","rental":{"rentalId":"r_live","status":"Failed"}}`, "is Failed, so it will not accept SSH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			url := rentaltest.NewReadAPI(t, func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			})
			got := rentaltest.Run(t.Context(), newWaitCmd(&waitCommander{probe: rentalcmd.SSHWait{PollInterval: time.Millisecond}}), "r_live", "--api-url", url, "--timeout", "1s")
			if got.Err == nil || !strings.Contains(got.Err.Error(), tc.want) || got.Stdout != "" || calls.Load() != 1 || strings.Contains(got.Stderr, "retrying") {
				t.Fatalf("wait = %+v, calls = %d", got, calls.Load())
			}
			if tc.status != http.StatusOK && hyperbolic.StatusCode(got.Err) != tc.status {
				t.Errorf("wait discarded HTTP status: %v", got.Err)
			}
		})
	}
}

func TestWaitRetriesTransientLookupErrors(t *testing.T) {
	var calls atomic.Int32
	url := rentaltest.NewReadAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = fmt.Fprint(w, `{"code":"SERVICE_UNAVAILABLE","message":"try again"}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"state":"active","rental":{"rentalId":"r_live","status":"Running","sshEndpoints":[{"user":"ubuntu","host":"203.0.113.10","port":22}]}}`)
	})
	ready := func(context.Context, hyperbolic.SSHEndpoint) bool { return true }
	got := rentaltest.Run(t.Context(), newWaitCmd(&waitCommander{probe: rentalcmd.SSHWait{PollInterval: time.Millisecond, Ready: ready}}), "r_live", "--api-url", url, "--timeout", "1s")
	if got.Err != nil || got.Stdout != "r_live\n" || calls.Load() != 2 || !strings.Contains(got.Stderr, "retrying") {
		t.Fatalf("wait = %+v, calls = %d", got, calls.Load())
	}
}

func TestWaitTimeoutAndCancellationExplainRecovery(t *testing.T) {
	srv := rentaltest.NewServer(t)
	id := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusPending)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name, timeout string
		ctx           context.Context
		cause         error
	}{
		{"timeout", "30ms", t.Context(), context.DeadlineExceeded},
		{"cancellation", "1s", ctx, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := rentaltest.Run(tc.ctx, NewWaitCmd(), id, "--api-url", srv.URL, "--timeout", tc.timeout)
			if !errors.Is(got.Err, tc.cause) || got.Stdout != "" || !strings.Contains(got.Stderr, id) {
				t.Fatalf("wait = %+v, want %v and ID on stderr", got, tc.cause)
			}
			for _, want := range []string{"may still be billing", "hb status " + id, "hb wait " + id, "hb terminate " + id} {
				if !strings.Contains(got.Err.Error(), want) {
					t.Errorf("wait error lacks %q: %v", want, got.Err)
				}
			}
		})
	}
}

func TestWaitRejectsInvalidInputBeforeFetching(t *testing.T) {
	var calls atomic.Int32
	url := rentaltest.NewReadAPI(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	for _, args := range [][]string{nil, {""}, {"r_a", "r_b"}, {"r_live", "--timeout", "0s"}} {
		got := rentaltest.Run(t.Context(), NewWaitCmd(), append(args, "--api-url", url)...)
		if got.Err == nil || got.Stdout != "" || calls.Load() != 0 {
			t.Errorf("hb wait %q = %+v, calls %d", args, got, calls.Load())
		}
	}
}

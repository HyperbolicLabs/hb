package gpus

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/HyperbolicLabs/hb/internal/config"
	api "github.com/HyperbolicLabs/hb/internal/rentaloptions"
)

type recorder struct {
	messages []string
	err      error
}

func (r *recorder) send(_ context.Context, _, message string) error {
	r.messages = append(r.messages, message)
	return r.err
}

func TestGpusSpotDistinguishesReportedCapacityFromRentableOffers(t *testing.T) {
	public := h100SpotCapacity()
	public.SpotCostPerHourCents = ptr(123.0) // no eligibility, so no price in the table
	soldOut := rtxEightWithSpot()
	soldOut.SpotAvailable = ptr(7)
	soldOut.Region = "sold-out"
	for _, tc := range []struct {
		name   string
		key    string
		args   []string
		want   []string
		absent []string
	}{
		{
			name:   "reports capacity and access for each offer",
			want:   []string{"h100 1 vm us-east-1 - 4 GPUs reported only -", "rtx-6000-pro 8 vm us-east-4 $10.32 192 GPUs rentable 5 min"},
			absent: []string{"sold-out", "$1.23", "$1.29", "$16.72"},
		},
		{
			name:   "same filters with an exact size",
			args:   []string{"RTX", "--count=8", "--type=vm"},
			want:   []string{"rtx-6000-pro 8 vm us-east-4 $10.32 192 GPUs rentable 5 min"},
			absent: []string{"h100", "sold-out", "$1.29"},
		},
		{
			name:   "explains public capacity without a key",
			args:   []string{"h100"},
			want:   []string{"4 GPUs reported only", "need an API key"},
			absent: []string{"rtx", "$1.23"},
		},
		{
			name:   "a key alone does not make public capacity rentable",
			key:    "secret",
			args:   []string{"h100"},
			want:   []string{"4 GPUs reported only", "not an offer this account can rent"},
			absent: []string{"$1.23"},
		},
		{
			name: "no matching spot capacity",
			args: []string{"h200"},
			want: []string{"No matching spot capacity right now."},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newFakeAPI(t, []api.RentalOption{public, rtxEightWithSpot(), soldOut})
			t.Setenv(config.EnvAPIKey, tc.key)
			var rec recorder
			args := append([]string{"--api-url", srv.URL, "--spot"}, tc.args...)
			got := run(context.Background(), newGpusCmd(&gpusCommander{send: rec.send}), args...)
			if got.err != nil {
				t.Fatal(got.err)
			}
			words := strings.Join(strings.Fields(got.stdout), " ")
			for _, want := range tc.want {
				if !strings.Contains(words, want) {
					t.Errorf("stdout = %q, want %q", got.stdout, want)
				}
			}
			for _, absent := range tc.absent {
				if strings.Contains(words, absent) {
					t.Errorf("stdout = %q, do not want %q", got.stdout, absent)
				}
			}
			if srv.requests.Load() != 1 || len(rec.messages) != 0 {
				t.Errorf("spot without --watch and --notify should only fetch once: %d requests, alerts %q", srv.requests.Load(), rec.messages)
			}
		})
	}
}

func TestGpusSpotWatchNotifiesOnlyForFreshMatchesAndKeepsRawJSON(t *testing.T) {
	const spot = `[{"enabled":true,"gpuType":"rtx-6000-pro","gpuCount":8,"region":"us-east-4","spotAvailable":192,"supportsSpot":true,"spotCostPerHourCents":1032,"newField":{"unknown":true}}]`
	offTerm := []api.RentalOption{h100Single}
	// A failed poll is neither a JSON result nor observed disappearance.
	srv := newFakeAPI(t, json.RawMessage(spot), 502, json.RawMessage(spot), offTerm, json.RawMessage(spot))
	var rec recorder

	cmd := newGpusCmd(&gpusCommander{query: fastQuery(), send: rec.send})
	got := run(cancelAfter(t, srv, 5), cmd, "--api-url", srv.URL, "--spot", "--watch", "--notify", "--json", "--interval", "2ms")
	if got.err != nil {
		t.Fatal(got.err)
	}
	if want := "8x rtx-6000-pro in us-east-4 at $10.32/hr"; len(rec.messages) != 2 || rec.messages[0] != want || rec.messages[1] != want {
		t.Errorf("sent %q, want %q at the start and when capacity came back", rec.messages, want)
	}
	if !strings.HasPrefix(got.stdout, strings.Join([]string{spot, spot, "[]", spot, ""}, "\n")) {
		t.Errorf("want one compact raw JSON result per successful poll, got %q", got.stdout)
	}
	if !strings.Contains(got.stderr, ": 502; retrying in 2ms") {
		t.Errorf("expected retry diagnostic on stderr: %q", got.stderr)
	}
}

func TestGpusWatchNotifiesOnDemandMatchesByDefault(t *testing.T) {
	soldOut := rtxEightWithSpot()
	soldOut.TotalAvailable = ptr(7)
	spotOnly := rtxEightWithSpot()
	spotOnly.SpotOnly = true
	srv := newFakeAPI(t, []api.RentalOption{h100Single, h100Single, soldOut, spotOnly})
	var rec recorder

	cmd := newGpusCmd(&gpusCommander{query: fastQuery(), send: rec.send})
	got := run(cancelAfter(t, srv, 2), cmd, "--api-url", srv.URL, "--watch", "--notify", "--interval", "2ms")
	if got.err != nil {
		t.Fatal(got.err)
	}
	if want := "1x h100 in us-east-1 at $3.49/hr"; len(rec.messages) != 1 || rec.messages[0] != want {
		t.Errorf("sent %q, want only the unique on-demand match %q", rec.messages, want)
	}
	if !strings.Contains(got.stdout, "refreshing every 2ms, Ctrl+C to stop") || !strings.Contains(got.stdout, "ON-DEMAND MAX") {
		t.Errorf("watch should repeat the overview with a header: %q", got.stdout)
	}
}

func TestGpusWatchIsQuietWithoutNotify(t *testing.T) {
	for _, mode := range [][]string{nil, {"--spot"}} {
		t.Run(strings.Join(mode, " "), func(t *testing.T) {
			srv := newFakeAPI(t, []api.RentalOption{rtxEightWithSpot()})
			var rec recorder
			cmd := newGpusCmd(&gpusCommander{query: fastQuery(), send: rec.send})
			args := append([]string{"--api-url", srv.URL, "--watch", "--interval", "2ms"}, mode...)
			got := run(cancelAfter(t, srv, 2), cmd, args...)
			if got.err != nil {
				t.Fatal(got.err)
			}
			if len(rec.messages) != 0 || got.stderr != "" {
				t.Errorf("watch should not notify by default: alerts %q, stderr %q", rec.messages, got.stderr)
			}
		})
	}
}

func TestGpusWatchRingsTheBellWhenNotificationsFail(t *testing.T) {
	public := []api.RentalOption{h100SpotCapacity()}
	srv := newFakeAPI(t, public, []api.RentalOption{}, public)
	rec := recorder{err: errors.ErrUnsupported}
	cmd := newGpusCmd(&gpusCommander{query: fastQuery(), send: rec.send})
	got := run(cancelAfter(t, srv, 3), cmd, "--api-url", srv.URL, "--spot", "--watch", "--notify", "--json", "--interval", "2ms")
	if got.err != nil {
		t.Fatal(got.err)
	}
	if strings.Count(got.stderr, "Desktop notifications are not available here") != 1 ||
		strings.Count(got.stderr, "\aSpot capacity: 1x h100 in us-east-1 (reported capacity only)") != 2 {
		t.Errorf("want one notice and two bells on stderr, got %q", got.stderr)
	}
	if strings.Contains(got.stdout, "\a") || strings.Contains(got.stdout, "Desktop notifications") {
		t.Errorf("notification fallback polluted stdout: %q", got.stdout)
	}
}

func h100SpotCapacity() api.RentalOption {
	o := h100Single
	o.SpotAvailable = ptr(4)
	return o
}

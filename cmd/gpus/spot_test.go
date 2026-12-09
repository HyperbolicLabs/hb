package gpus

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	api "github.com/HyperbolicLabs/hb/internal/rentaloptions"
)

// recorder stands in for the desktop notifier.
type recorder struct {
	mu       sync.Mutex
	messages []string
	err      error
}

func (r *recorder) send(_ context.Context, _, message string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messages = append(r.messages, message)
	return r.err
}

func TestSpotOnce(t *testing.T) {
	unrentable := rtxEight
	unrentable.SpotAvailable = ptr(192)

	for _, tc := range []struct {
		name       string
		options    []api.RentalOption
		args       []string
		wantOut    []string
		wantNotify []string
	}{
		{
			name:       "lists only spot capacity, and notifies with the price",
			options:    []api.RentalOption{h100Single, rtxEightWithSpot()},
			wantOut:    []string{"rtx-6000-pro", "$10.32", "$1.29", "5 min"},
			wantNotify: []string{"8x rtx-6000-pro in us-east-4 at $10.32/hr"},
		},
		{
			name:    "says so, and stays quiet, when there is none",
			options: []api.RentalOption{h100Single},
			wantOut: []string{"No matching spot capacity right now."},
		},
		{
			name:    "filters before looking for spot capacity",
			options: []api.RentalOption{rtxEightWithSpot()},
			args:    []string{"--gpu", "h100"},
			wantOut: []string{"No matching spot capacity right now."},
		},
		{
			name:       "capacity the caller cannot rent has no price, and says why",
			options:    []api.RentalOption{unrentable},
			wantOut:    []string{"192 GPUs", "need an API key"},
			wantNotify: []string{"8x rtx-6000-pro in us-east-4"},
		},
		{
			name:    "sends nothing with --no-notify",
			options: []api.RentalOption{rtxEightWithSpot()},
			args:    []string{"--no-notify"},
			wantOut: []string{"rtx-6000-pro"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newFakeAPI(t, tc.options)
			var rec recorder

			args := append([]string{"--api-url", srv.URL, "--once"}, tc.args...)
			got := run(context.Background(), newSpotCmd(&spotCommander{send: rec.send}), args...)
			if got.err != nil {
				t.Fatalf("Execute() = %v", got.err)
			}
			for _, want := range tc.wantOut {
				if !strings.Contains(got.stdout, want) {
					t.Errorf("stdout = %q, want it to contain %q", got.stdout, want)
				}
			}
			if strings.Contains(got.stdout, "h100 ") {
				t.Errorf("stdout lists an option with no spot capacity: %q", got.stdout)
			}
			if strings.Join(rec.messages, ";") != strings.Join(tc.wantNotify, ";") {
				t.Errorf("notifications = %q, want %q", rec.messages, tc.wantNotify)
			}
		})
	}
}

func TestSpotNotifiesOnlyWhenCapacityNewlyAppears(t *testing.T) {
	spot := []api.RentalOption{rtxEightWithSpot()}
	none := []api.RentalOption{}
	// A failed poll in the middle must not make hb forget what it announced.
	srv := newFakeAPI(t, spot, 502, spot, none, spot, spot)
	var rec recorder

	cmd := newSpotCmd(&spotCommander{query: fastQuery(), send: rec.send})
	got := run(cancelAfter(t, srv, 6), cmd, "--api-url", srv.URL, "--json", "--interval", "2ms")
	if got.err != nil {
		t.Fatalf("Execute() = %v", got.err)
	}
	if len(rec.messages) != 2 {
		t.Errorf("sent %d notifications, want 2 (at the start, and when capacity came back): %q", len(rec.messages), rec.messages)
	}
	if first := strings.SplitN(got.stdout, "\n", 2)[0]; !strings.HasPrefix(first, `[{"`) {
		t.Errorf("first poll is not one line of JSON: %q", first)
	}
}

func TestSpotRingsTheBellWhenNotificationsFail(t *testing.T) {
	srv := newFakeAPI(t, []api.RentalOption{rtxEightWithSpot(), h100SpotCapacity()})
	rec := recorder{err: errors.ErrUnsupported}

	got := run(context.Background(), newSpotCmd(&spotCommander{send: rec.send}), "--api-url", srv.URL, "--once")
	if got.err != nil {
		t.Fatalf("Execute() = %v", got.err)
	}
	for _, want := range []string{"Desktop notifications are not available here", "\aSpot available: 1x h100 in us-east-1, and 1 more"} {
		if !strings.Contains(got.stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", got.stderr, want)
		}
	}
}

func h100SpotCapacity() api.RentalOption {
	o := h100Single
	o.SpotAvailable = ptr(4)
	return o
}

package gpus

import (
	"context"
	"strings"
	"testing"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
)

func TestPreparationRejectsUnsafeURLWithoutFetching(t *testing.T) {
	for _, constructor := range []struct {
		name string
		new  func() *naja.Command
	}{
		{"gpus", NewGpusCmd},
		{"spot", NewSpotCmd},
	} {
		t.Run(constructor.name, func(t *testing.T) {
			srv := newFakeAPI(t, []rentaloptions.RentalOption{h100Single})
			got := run(context.Background(), constructor.new(), "--api-url", "http://remote.example.com")
			if got.err == nil || !strings.Contains(got.err.Error(), "refusing plaintext") {
				t.Fatalf("error = %v, want rejection before execution", got.err)
			}
			if srv.requests.Load() != 0 || got.stdout != "" {
				t.Fatalf("preparation failure produced requests/output: %+v", got)
			}
		})
	}
}

func TestMinimumIntervalIsCommandLocal(t *testing.T) {
	srv := newFakeAPI(t, []rentaloptions.RentalOption{h100Single})
	args := []string{"--api-url", srv.URL, "--interval", "2ms"}
	fast := newGpusCmd(&gpusCommander{query: fastQuery()})
	if got := run(context.Background(), fast, args...); got.err != nil {
		t.Fatalf("injected command interval: %v", got.err)
	}
	if got := run(context.Background(), NewGpusCmd(), args...); got.err == nil {
		t.Fatal("test override leaked into a separately constructed command")
	}
}

func TestSpotHistoryBelongsToOneExecution(t *testing.T) {
	srv := newFakeAPI(t, []rentaloptions.RentalOption{rtxEightWithSpot()})
	var rec recorder
	cmd := newSpotCmd(&spotCommander{send: rec.send})
	for range 2 {
		got := run(context.Background(), cmd, "--api-url", srv.URL, "--once")
		if got.err != nil {
			t.Fatal(got.err)
		}
	}
	if len(rec.messages) != 2 {
		t.Fatalf("notifications = %d, want one per execution", len(rec.messages))
	}
}

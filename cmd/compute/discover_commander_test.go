package compute

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
)

type discoverReadCounter struct {
	reads int
}

func (r *discoverReadCounter) Read(_ []byte) (int, error) {
	r.reads++
	return 0, io.EOF
}

func TestDiscoverPreparationRejectsUnsafeURLWithoutFetching(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"exact discovery", []string{"h100", "--count", "1"}},
		{"on-demand watch", []string{"--watch", "--notify"}},
		{"spot watch", []string{"--spot", "--watch", "--notify"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newDiscoverFakeAPI(t, []rentaloptions.RentalOption{discoverH100Single})
			t.Setenv(config.EnvAPIURL, srv.URL)
			t.Setenv(config.EnvAPIKey, "secret")
			var in discoverReadCounter
			var stdout, stderr bytes.Buffer
			cmd := NewDiscoverCmd()
			cmd.SetArgs(append([]string{"--api-url", "http://remote.example.com"}, tc.args...))
			cmd.SetIn(&in)
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			err := cmd.ExecuteContext(context.Background())
			if err == nil || !strings.Contains(err.Error(), "refusing plaintext") {
				t.Fatalf("error = %v, want rejection before execution", err)
			}
			if in.reads != 0 || srv.requests.Load() != 0 || stdout.Len() != 0 {
				t.Fatalf("preparation failure read stdin or sent requests/output: %d reads, %d requests, stdout %q", in.reads, srv.requests.Load(), &stdout)
			}
		})
	}
}

func TestDiscoverMinimumIntervalIsCommandLocal(t *testing.T) {
	srv := newDiscoverFakeAPI(t, []rentaloptions.RentalOption{discoverH100Single})
	args := []string{"--api-url", srv.URL, "--interval", "2ms"}
	fast := newDiscoverCmd(&discoverCommander{query: fastDiscoverQuery()})
	if got := runDiscover(context.Background(), fast, args...); got.err != nil {
		t.Fatalf("injected command interval: %v", got.err)
	}
	if got := runDiscover(context.Background(), NewDiscoverCmd(), args...); got.err == nil {
		t.Fatal("test override leaked into a separately constructed command")
	}
}

func TestDiscoverWatchHistoryBelongsToOneExecution(t *testing.T) {
	srv := newDiscoverFakeAPI(t, []rentaloptions.RentalOption{discoverRTXEightWithSpot()})
	var rec discoverNotifier
	cmd := newDiscoverCmd(&discoverCommander{query: fastDiscoverQuery(), send: rec.send})
	for range 2 {
		got := runDiscover(cancelDiscoverAfter(t, srv, srv.requests.Load()+1), cmd, "--api-url", srv.URL, "--spot", "--watch", "--notify", "--interval", "2ms")
		if got.err != nil {
			t.Fatal(got.err)
		}
	}
	if len(rec.messages) != 2 {
		t.Fatalf("notifications = %d, want one per execution", len(rec.messages))
	}
}

package gpus

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/naja-go/naja"

	api "github.com/HyperbolicLabs/hb/internal/rentaloptions"
)

func TestRentDiscoveryMatchesLegacyOneShotJSON(t *testing.T) {
	for _, tc := range []struct {
		name   string
		oldCmd func() *naja.Command
		newCmd func() *naja.Command
		args   []string
	}{
		{"options", NewGpusCmd, NewRentOptionsCmd, []string{"--gpu", "rtx", "--min-count", "8"}},
		{"watch", NewSpotCmd, NewRentWatchCmd, []string{"--once", "--no-notify"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newFakeAPI(t, []api.RentalOption{h100Single, rtxEightWithSpot()})
			base := append([]string{"--api-url", srv.URL}, tc.args...)
			legacy := run(t.Context(), tc.oldCmd(), append(base, "--json")...)
			rent := run(t.Context(), tc.newCmd(), append(base, "--output", "json")...)
			if legacy.err != nil || rent.err != nil || !json.Valid([]byte(rent.stdout)) || legacy.stdout != rent.stdout || rent.stderr != "" {
				t.Fatalf("legacy=%+v, rent=%+v", legacy, rent)
			}
		})
	}
}

func TestRentDiscoveryRepeatingNDJSONAndModeValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		newCmd func() *naja.Command
		args   []string
	}{
		{"options", func() *naja.Command { return newOptionsCmd(&gpusCommander{query: fastQuery()}, "options", false, "") }, []string{"--watch"}},
		{"watch", func() *naja.Command {
			return newWatchCmd(&spotCommander{query: fastQuery()}, "watch", "hb rent watch", false)
		}, []string{"--no-notify"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newFakeAPI(t, []api.RentalOption{rtxEightWithSpot()})
			base := append([]string{"--api-url", srv.URL, "--interval", "2ms"}, tc.args...)
			invalid := run(t.Context(), tc.newCmd(), append(base, "--output", "json")...)
			if invalid.err == nil || !strings.Contains(invalid.err.Error(), "text or ndjson") || srv.requests.Load() != 0 {
				t.Fatalf("invalid format = %+v, requests = %d", invalid, srv.requests.Load())
			}
			got := run(cancelAfter(t, srv, 2), tc.newCmd(), append(base, "--output", "ndjson")...)
			lines := strings.Split(strings.TrimSpace(got.stdout), "\n")
			if got.err != nil || len(lines) < 2 || got.stderr != "" {
				t.Fatalf("repeat view: %+v", got)
			}
			for _, line := range lines {
				if !strings.HasPrefix(line, "[{") || !json.Valid([]byte(line)) {
					t.Fatalf("not one JSON array per poll: %q", line)
				}
			}
		})
	}
}

package rent

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestListAndHistoryPaginateUntilExactLabelMatches(t *testing.T) {
	for _, verb := range []string{"list", "history"} {
		t.Run(verb, func(t *testing.T) {
			var mu sync.Mutex
			var seen []string
			srv := rentalServer(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				n := len(seen) + 1
				if r.Method != http.MethodGet {
					t.Errorf("unexpected method: %s", r.Method)
				}
				label := []string{"Job", "job", "job"}[min(n, 3)-1]
				items := fmt.Sprintf(`[{"rentalId":"r%d","label":%q,"terminatedAt":"2027-01-01T00:00:00Z"}]`, n, label)
				if verb == "list" {
					if r.URL.Path != "/v2/on-demand/rentals/active" {
						t.Errorf("active path = %s", r.URL.Path)
					}
					seen = append(seen, r.URL.Query().Get("page"))
					respond(w, fmt.Sprintf(`{"page":%d,"totalPages":3,"items":%s}`, n, items))
					return
				}
				if r.URL.Path != "/v2/on-demand/rentals/history" {
					t.Errorf("history path = %s", r.URL.Path)
				}
				seen = append(seen, r.URL.Query().Get("cursor"))
				cursor := "null"
				if n < 3 {
					cursor = fmt.Sprintf(`"cursor-%d"`, n)
				}
				respond(w, fmt.Sprintf(`{"nextCursor":%s,"items":%s}`, cursor, items))
			})
			for _, mode := range []string{"limit", "all"} {
				args := []string{verb, "--label", "job", "--output", "json"}
				wantPages := []string{"1", "2", "3"}
				if verb == "history" {
					wantPages = []string{"", "cursor-1", "cursor-2"}
				}
				if mode == "limit" {
					args = append(args, "--limit", "1")
					wantPages = wantPages[:2]
				} else {
					args = append(args, "--all")
				}
				got := mustJSON[[]struct{ RentalID string }](t, run(t, t.Context(), NewRentCmd(), srv.URL, args...))
				if len(got) != len(wantPages)-1 || got[0].RentalID != "r2" || (mode == "all" && got[1].RentalID != "r3") {
					t.Fatalf("%s result = %+v", mode, got)
				}
				mu.Lock()
				pages := seen
				seen = nil
				mu.Unlock()
				if !slices.Equal(pages, wantPages) {
					t.Fatalf("%s visited %q, want %q", mode, pages, wantPages)
				}
			}
			expectError(t, run(t, t.Context(), NewRentCmd(), srv.URL, verb, "--all", "--limit", "25"), "cannot be combined")
		})
	}
}

func TestShowTerminatedDoesNotAdvertiseSSH(t *testing.T) {
	srv := rentalServer(t, func(w http.ResponseWriter, _ *http.Request) {
		respond(w, `{"state":"terminated","rental":{"rentalId":"r1","terminatedAt":"2027-01-01T00:00:00Z","sshEndpoints":[{"host":"host.example","port":22,"user":"ubuntu"}]}}`)
	})
	got := run(t, t.Context(), NewShowCmd(), srv.URL, "r1")
	if got.err != nil || !strings.Contains(got.stdout, "Status: Terminated") || strings.Contains(got.stdout, "SSH endpoint") {
		t.Fatalf("show ended rental = %+v", got)
	}
}

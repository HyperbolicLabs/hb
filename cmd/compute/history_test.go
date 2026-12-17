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

func TestHistoryReadsOnePageAndPreservesCursor(t *testing.T) {
	const cursor = "p/a+?'"
	var calls atomic.Int32
	url := newReadAPI(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v2/on-demand/rentals/history" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		q := r.URL.Query()
		switch {
		case !q.Has("termType") && !q.Has("cursor") && q.Get("limit") == "25":
			_, _ = fmt.Fprint(w, `{"items":null,"nextCursor":null,"totalCount":0}`)
		case q.Get("termType") == "spot" && !q.Has("cursor") && q.Get("limit") == "2":
			_, _ = fmt.Fprint(w, `{"items":[{"rentalId":"r_recent","label":"training","gpuCount":4,"gpuType":"h100","region":"us-central-1","currentTerm":{"termType":"spot"},"terminatedAt":"2026-12-11T10:00:00-05:00"},{"rentalId":"r_other"}],"nextCursor":"p/a+?'","totalCount":3}`)
		case q.Get("termType") == "spot" && q.Get("cursor") == cursor && q.Get("limit") == "2":
			_, _ = fmt.Fprint(w, `{"items":[{"rentalId":"r_older"}],"nextCursor":null}`)
		default:
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	cmd := NewHistoryCmd()
	got := runCompute(t.Context(), cmd, "--spot", "--limit", "2", "--api-url", url)
	if got.err != nil || calls.Load() != 1 {
		t.Fatalf("history = %+v (%d calls), want one request", got, calls.Load())
	}
	for _, want := range []string{"r_recent", "r_other", "training", "4x h100", "us-central-1", "spot", "2026-12-11T15:00:00Z"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("history lacks %q:\n%s", want, got.stdout)
		}
	}
	if strings.Index(got.stdout, "r_recent") >= strings.Index(got.stdout, "r_other") || strings.Contains(got.stdout, "Next page:") {
		t.Errorf("unexpected history table: %q", got.stdout)
	}
	if want := `Next page: hb compute history --spot --limit 2 '--cursor=p/a+?'\''' --api-url ` + url + "\n"; got.stderr != want {
		t.Errorf("pagination hint = %q, want %q", got.stderr, want)
	}

	got = runCompute(t.Context(), cmd, "--spot", "--limit", "2", "--json")
	var page hyperbolic.RentalHistoryPage
	if err := json.Unmarshal([]byte(got.stdout), &page); err != nil || got.err != nil || got.stderr != "" || calls.Load() != 2 || len(page.Items) != 2 || page.Items[0].RentalID != "r_recent" || page.NextCursor.GetOrEmpty() != cursor || page.TotalCount.GetOrEmpty() != 3 {
		t.Fatalf("first history JSON page = %+v (decode %v, calls %d)", got, err, calls.Load())
	}
	got = runCompute(t.Context(), cmd, "--spot", "--limit", "2", "--cursor", cursor, "--output", "json")
	page = hyperbolic.RentalHistoryPage{}
	if err := json.Unmarshal([]byte(got.stdout), &page); err != nil || got.err != nil || got.stderr != "" || calls.Load() != 3 || len(page.Items) != 1 || page.Items[0].RentalID != "r_older" || page.NextCursor.GetOrEmpty() != "" || page.TotalCount.GetOrEmpty() != 0 {
		t.Fatalf("last history JSON page = %+v (decode %v, calls %d)", got, err, calls.Load())
	}
	got = runCompute(t.Context(), cmd)
	if got.err != nil || got.stdout != "No ended machines on this page.\n" || got.stderr != "" || calls.Load() != 4 {
		t.Fatalf("unfiltered history after pagination = %+v (%d calls)", got, calls.Load())
	}
	got = runCompute(t.Context(), cmd, "--json")
	if got.err != nil || !strings.Contains(got.stdout, `"items": []`) || got.stderr != "" || calls.Load() != 5 {
		t.Fatalf("empty history --json = %+v (%d calls)", got, calls.Load())
	}
}

func TestHistoryRejectsInvalidInputBeforeFetching(t *testing.T) {
	var calls atomic.Int32
	url := newReadAPI(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--api-url", url, "--limit", "0"}, "--limit must be between 1 and 100"},
		{[]string{"--api-url", url, "--limit", "101"}, "--limit must be between 1 and 100"},
		{[]string{"--api-url", url, "--cursor", strings.Repeat("x", 513)}, "--cursor must be at most 512 characters"},
		{[]string{"--api-url", "http://example.invalid", "--json"}, "refusing plaintext base URL"},
	} {
		cmd := NewHistoryCmd()
		cmd.SetIn(forbiddenInput{t: t})
		got := runCompute(t.Context(), cmd, tc.args...)
		if got.err == nil || !strings.Contains(got.err.Error(), tc.want) || got.stdout != "" || calls.Load() != 0 {
			t.Errorf("history %q = %v (stdout %q, %d calls); want %q", tc.args, got.err, got.stdout, calls.Load(), tc.want)
		}
	}
}

func TestHistoryRejectedCredentialIsExplained(t *testing.T) {
	url := newReadAPI(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	got := runCompute(t.Context(), NewHistoryCmd(), "--api-url", url, "--json")
	if !hyperbolic.IsUnauthorized(got.err) || !strings.Contains(got.err.Error(), "run `hb account key`") || got.stdout != "" {
		t.Fatalf("history with rejected credential = %+v", got)
	}
}

package cmd_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"

	"github.com/HyperbolicLabs/hb/internal/config"
)

func TestCompletionAndUnconfirmedWritesNeverRefresh(t *testing.T) {
	var calls atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer issuer.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != hyperbolictest.PathActiveRentals || r.Header.Get("Authorization") != "Bearer cached" {
			t.Error("unexpected API request")
		}
		_, _ = fmt.Fprint(w, `{"totalPages":1,"items":[{"rentalId":"r_live"}]}`)
	}))
	defer api.Close()
	saveExpiredLogin(t, issuer.URL, api.URL)
	complete := func() string { return completeCompute(t, "ssh", "--api-url", api.URL, "") }
	if got := complete(); got != ":4\n" {
		t.Fatalf("expired session suggested %q", got)
	}
	for _, args := range [][]string{
		{"volume", "create", "--region", "us-central-1", "--size-gb", "256"},
		{"ssh-key", "remove", "42"},
		{"compute", "rent", "h100"},
		{"compute", "terminate", "r_live"},
		{"kubernetes", "create", "training", "--gpu", "h100", "--gpus-per-node", "8", "--nodes", "1"},
		{"kubernetes", "scale", "cluster-1", "pool-1", "--nodes", "2"},
		{"kubernetes", "delete", "cluster-1"},
	} {
		_, _, err := runAuth(t, append(args, "--api-url", api.URL, "--json")...)
		if err == nil || !strings.Contains(err.Error(), "confirmation required") {
			t.Errorf("%v: want confirmation error, got %v", args, err)
		}
	}
	s := &config.Session{AccessToken: "cached", ExpiresAt: time.Now().Add(time.Hour).Unix(), APIURL: api.URL}
	if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
	if got := complete(); got != "r_live\n:4\n" || calls.Load() != 0 {
		t.Fatalf("completion = %q, issuer calls = %d", got, calls.Load())
	}
}

func TestDiscoverPublicFallback(t *testing.T) {
	for _, tc := range []struct {
		name     string
		key      string
		status   int
		wantAnon bool
	}{
		{"revoked refresh", "", 0, true},
		{"rejected session", "", 401, true},
		{"forbidden session", "", 403, false},
		{"rejected API key", "configured", 401, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var signed, public atomic.Int32
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != hyperbolictest.PathRentalOptions {
					t.Error("unexpected API request")
				}
				if r.Header.Get("Authorization") != "" {
					if signed.Add(1) != 1 || tc.status == 0 {
						t.Error("unexpected authenticated request")
						w.WriteHeader(500)
						return
					}
					w.WriteHeader(tc.status)
					return
				}
				public.Add(1)
				_, _ = fmt.Fprint(w, `[]`)
			}))
			defer api.Close()
			saveExpiredLogin(t, rejectingIssuer(t), api.URL)
			t.Setenv(config.EnvAPIKey, tc.key)
			if tc.status != 0 {
				s := &config.Session{AccessToken: "cached", ExpiresAt: time.Now().Add(time.Hour).Unix(), APIURL: api.URL}
				if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
					t.Fatal(err)
				}
			}
			out, diagnostics, err := runAuth(t, "compute", "discover", "--json", "--api-url", api.URL)
			if tc.wantAnon {
				if err != nil || strings.TrimSpace(out) != "[]" || public.Load() != 1 || !strings.Contains(diagnostics, "public availability") {
					t.Fatalf("expected one anonymous GET and a warning: %q, %q, %v", out, diagnostics, err)
				}
			} else if hyperbolic.StatusCode(err) != tc.status || public.Load() != 0 || out != "" {
				t.Fatalf("unexpected fallback: %q, %q, %v", out, diagnostics, err)
			}
			if tc.status != 0 {
				if s, err := config.LoadSession(); err != nil || s == nil || signed.Load() != 1 {
					t.Fatalf("expected one authenticated attempt and the original sign-in: %v", err)
				}
			}
		})
	}
}

package compute

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
	auth "github.com/HyperbolicLabs/hb/internal/session"
)

func TestDiscoverWatchFallsBackOnce(t *testing.T) {
	srv := newDiscoverFakeAPI(t, http.StatusUnauthorized, []rentaloptions.RentalOption{discoverH100Single})
	s := &config.Session{AccessToken: "expired-at-api", ExpiresAt: time.Now().Add(time.Hour).Unix(), APIURL: srv.URL}
	if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
	cmd := newDiscoverCmd(&discoverCommander{query: fastDiscoverQuery()})
	got := runDiscover(cancelDiscoverAfter(t, srv, 3), cmd, "--api-url", srv.URL, "--watch", "--interval", "2ms")
	if got.err != nil || srv.lastAuth.Load() != "" || strings.Count(got.stderr, "public availability") != 1 || !strings.Contains(got.stdout, "Spot prices require") {
		t.Fatalf("watch did not stay public after rejection: %q, %q, %v", got.stdout, got.stderr, got.err)
	}
}

func TestWaitStopsOnLogoutBetweenPolls(t *testing.T) {
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return nil, nil }); err != nil {
			t.Error(err)
		}
		_, _ = fmt.Fprint(w, `{"state":"active","rental":{"rentalId":"r_live","status":"Pending"}}`)
	}))
	defer api.Close()
	useAPI(t, api.URL, "")
	s := &config.Session{AccessToken: "cached", ExpiresAt: time.Now().Add(time.Hour).Unix(), APIURL: api.URL}
	if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
	cmd := newWaitCmd(&waitCommander{probe: sshWait{pollInterval: time.Millisecond}})
	got := runCompute(t.Context(), cmd, "r_live", "--timeout", "1s")
	if !errors.Is(got.err, auth.ErrLoginRequired) || calls.Load() != 1 || strings.Contains(got.stderr, "retrying") {
		t.Fatalf("wait retried after logout: %q, %v", got.stderr, got.err)
	}
}

func TestTerminateRejectsLoginChangedDuringConfirmation(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer first" {
			t.Error("sent a mutation or changed credentials")
		}
		_, _ = fmt.Fprint(w, `{"state":"active","rental":{"rentalId":"r_live","status":"Running"}}`)
	}))
	defer srv.Close()
	useAPI(t, srv.URL, "")
	save := func(id string) error {
		return config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) {
			return &config.Session{LoginID: id, AccessToken: id, ExpiresAt: time.Now().Add(time.Hour).Unix(), APIURL: srv.URL}, nil
		})
	}
	if err := save("first"); err != nil {
		t.Fatal(err)
	}
	cmd := newTerminateCmd(&terminateCommander{confirm: func(string) error { return save("second") }})
	got := runCompute(t.Context(), cmd, "r_live")
	if !errors.Is(got.err, auth.ErrLoginChanged) || hyperbolic.IsOutcomeUnknown(got.err) || requests.Load() != 1 {
		t.Fatalf("terminate = %v, requests = %d; want only the original lookup", got.err, requests.Load())
	}
}

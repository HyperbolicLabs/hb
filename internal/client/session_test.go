package client

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/config"
)

func TestSessionNeverReplaysMutationOrFollowsCrossOriginRedirect(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "")
	var targets, reads, writes atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { targets.Add(1) }))
	defer target.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer access-token" {
			t.Errorf("missing bearer token on %s", r.Method)
		}
		if r.Method == http.MethodPost {
			writes.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		reads.Add(1)
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer api.Close()
	s := &config.Session{AccessToken: "access-token", RefreshToken: "refresh-token", ExpiresAt: time.Now().Add(time.Hour).Unix(), Issuer: target.URL, ClientID: "client", APIURL: api.URL}
	if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
	resolved, err := Resolve(api.URL, AuthRequired)
	if err != nil || !resolved.UsesSession() {
		t.Fatalf("Resolve() found no credential: %v", err)
	}
	c := resolved.Client
	if _, err := c.Rentals.Create(t.Context(), hyperbolic.CreateRentalParams{}); !hyperbolic.IsUnauthorized(err) {
		t.Errorf("Create() = %v, want unauthorized", err)
	}
	if _, err := c.Rentals.Options(t.Context()); err == nil || !strings.Contains(err.Error(), "different API origin") {
		t.Errorf("Options() = %v, want blocked redirect", err)
	}
	if reads.Load() != 1 || writes.Load() != 1 || targets.Load() != 0 {
		t.Errorf("reads=%d writes=%d other requests=%d, want 1, 1, 0", reads.Load(), writes.Load(), targets.Load())
	}
}

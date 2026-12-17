package compute

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/config"
	auth "github.com/HyperbolicLabs/hb/internal/session"
)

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
			return &config.Session{LoginID: id, AccessToken: id, ExpiresAt: time.Now().Add(time.Hour).Unix()}, nil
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

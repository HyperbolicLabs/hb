package compute

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HyperbolicLabs/hb/internal/config"
)

func TestTerminateKeepsContextWhenAnotherCommandSwitches(t *testing.T) {
	var reads, writes atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer acme" {
			t.Error("rental requests must stay in the original account")
		}
		switch r.Method {
		case http.MethodGet:
			reads.Add(1)
			_, _ = fmt.Fprint(w, `{"state":"active","rental":{"rentalId":"r_live","status":"Running"}}`)
		case http.MethodPost:
			writes.Add(1)
			_, _ = fmt.Fprint(w, `{"rentalId":"r_live"}`)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	defer api.Close()
	useAPI(t, api.URL, "")
	expires := time.Now().Add(time.Hour).Unix()
	acme := config.Account{Kind: "organization", Organization: &config.Organization{ID: "org_acme", Slug: "acme", Name: "Acme"}}
	if err := config.UpdateAccounts(t.Context(), api.URL, func(a *config.Accounts, _ **config.Session) (bool, error) {
		a.Active, a.UserID = "org_acme", "user_123"
		a.Grants["org_acme"] = &config.Session{LoginID: "acme", AccessToken: "acme", APIURL: api.URL, UserID: a.UserID, ExpiresAt: expires, Account: acme, Verified: true}
		a.Grants["personal"] = &config.Session{LoginID: "personal", AccessToken: "personal", APIURL: api.URL, UserID: a.UserID, ExpiresAt: expires, Account: config.Account{Kind: "personal"}, Verified: true}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	cmd := newTerminateCmd(&terminateCommander{confirm: func(detail string) error {
		if !strings.Contains(detail, "Account: Acme") {
			t.Errorf("missing confirmation context: %s", detail)
		}
		return config.UpdateAccounts(t.Context(), api.URL, func(a *config.Accounts, _ **config.Session) (bool, error) {
			a.Active = "personal"
			return true, nil
		})
	}})
	got := runCompute(t.Context(), cmd, "r_live")
	if got.err != nil || reads.Load() != 1 || writes.Load() != 1 || !strings.Contains(got.stdout, "Account: Acme") {
		t.Fatalf("terminate = %q %v; reads %d, writes %d", got.stdout, got.err, reads.Load(), writes.Load())
	}
}

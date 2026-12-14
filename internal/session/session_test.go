package session

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/HyperbolicLabs/hb/internal/config"
)

func TestConcurrentRefreshUsesRotatingTokenOnce(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_, _ = fmt.Fprintf(w, `{"issuer":%[1]q,"authorization_endpoint":"%[1]s/authorize","token_endpoint":"%[1]s/token"}`, base)
		case "/token":
			if requests.Add(1) != 1 || r.ParseForm() != nil || r.PostForm.Get("refresh_token") != "old-refresh" {
				t.Error("unexpected refresh request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	s := &config.Session{RefreshToken: "old-refresh", Issuer: srv.URL, ClientID: "client"}
	if err := config.UpdateSession(t.Context(), func(*config.Session) (*config.Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
	var users sync.WaitGroup
	start := make(chan struct{})
	for range 8 {
		users.Go(func() {
			<-start
			if token, err := Token(t.Context()); err != nil || token != "new-access" {
				t.Errorf("Token() = %q, %v", token, err)
			}
		})
	}
	close(start)
	users.Wait()
	if n := requests.Load(); n != 1 {
		t.Errorf("refresh requests = %d, want one", n)
	}
	if s, err := config.LoadSession(); err != nil || s == nil || s.RefreshToken != "new-refresh" {
		t.Errorf("rotated token was not persisted (error %v)", err)
	}
}

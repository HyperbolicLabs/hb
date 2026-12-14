package oidc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// Loopback is the one-shot local server that catches the browser's redirect
// after sign-in (RFC 8252). It lives here, not in cmd/, so commands never
// import net/http (AGENTS.md).
type Loopback struct {
	state    string
	issuer   string
	listener net.Listener
	server   *http.Server
	results  chan loopbackResult
}

type loopbackResult struct {
	code string
	err  error
}

// StartLoopback serves /callback on loopback. Port 0 lets the OS choose a port.
func StartLoopback(state, issuer string, port int) (*Loopback, error) {
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, fmt.Errorf("starting the local sign-in listener: %w", err)
	}
	l := &Loopback{state: state, issuer: issuer, listener: listener, results: make(chan loopbackResult, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", l.handle)
	l.server = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = l.server.Serve(listener) }()
	return l, nil
}

// RedirectURI is the callback URL to register in the authorize request.
func (l *Loopback) RedirectURI() string {
	port := l.listener.Addr().(*net.TCPAddr).Port
	return fmt.Sprintf("http://127.0.0.1:%d/callback", port)
}

// Wait blocks until the callback arrives or ctx ends.
func (l *Loopback) Wait(ctx context.Context) (string, error) {
	select {
	case <-ctx.Done():
		return "", fmt.Errorf("waiting for browser sign-in: %w", ctx.Err())
	case res := <-l.results:
		return res.code, res.err
	}
}

// Close stops the listener.
func (l *Loopback) Close() { _ = l.server.Close() }

func (l *Loopback) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Expected a GET callback.", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	if q.Get("state") != l.state || (q.Has("iss") && q.Get("iss") != l.issuer) {
		// An unrelated or forged callback cannot consume the pending login.
		http.Error(w, "Invalid sign-in callback.", http.StatusBadRequest)
		return
	}
	var res loopbackResult
	switch {
	case q.Get("error") == "access_denied":
		res.err = errors.New("sign-in was denied")
	case q.Get("error") != "":
		res.err = errors.New("the sign-in issuer returned an authorization error")
	case q.Get("code") == "":
		res.err = errors.New("sign-in failed: no authorization code in the callback")
	default:
		res.code = q.Get("code")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if res.err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprint(w, "<html><body><h2>Sign-in failed</h2><p>You can close this tab and check the terminal.</p></body></html>")
	} else {
		_, _ = fmt.Fprint(w, "<html><body><h2>Authorization received</h2><p>You can close this tab and return to the terminal to finish signing in.</p></body></html>")
	}
	select {
	case l.results <- res:
	default:
	}
}

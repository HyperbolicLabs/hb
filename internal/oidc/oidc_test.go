package oidc

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDiscoveryRejectsUnexpectedIssuerAndEndpoints(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Endpoints)
		want   string
	}{
		{"issuer mismatch", func(e *Endpoints) { e.Issuer = "https://other.example" }, "issuer does not match"},
		{"plaintext token", func(e *Endpoints) { e.TokenEndpoint = "http://other.example/token" }, "invalid token endpoint"},
		{"cross-origin revocation", func(e *Endpoints) { e.RevocationEndpoint = "https://other.example/revoke" }, "revocation endpoint must be on the issuer origin"},
		{"cross-origin device", func(e *Endpoints) { e.DeviceEndpoint = "https://other.example/device" }, "device authorization endpoint must be on the issuer origin"},
		{"non-web authorization", func(e *Endpoints) { e.AuthorizationEndpoint = "file:///private" }, "invalid authorization endpoint"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				base := "http://" + r.Host
				e := Endpoints{Issuer: base, AuthorizationEndpoint: base + "/authorize", TokenEndpoint: base + "/token"}
				tc.change(&e)
				_ = json.NewEncoder(w).Encode(e)
			}))
			defer srv.Close()
			if _, err := New("client").Discover(t.Context(), srv.URL); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Discover() = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestIssuerOutageDoesNotInvalidateRefreshGrant(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(TokenError{Code: "invalid_grant"})
	}))
	defer srv.Close()
	if _, err := New("client").Refresh(t.Context(), srv.URL, "refresh-secret"); err == nil || InvalidGrant(err) {
		t.Fatalf("issuer outage classified as rejected grant: %v", err)
	}
}

func TestRefreshDoesNotFollowRedirect(t *testing.T) {
	var redirects atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirects.Add(1) }))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	if _, err := New("client").Refresh(t.Context(), srv.URL, "refresh-secret"); err == nil {
		t.Fatal("refresh accepted a redirect")
	}
	if n := redirects.Load(); n != 0 {
		t.Fatalf("sent the refresh request to the redirect target (%d requests)", n)
	}
}

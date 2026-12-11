package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
)

func TestValidateBaseURL(t *testing.T) {
	for _, raw := range []string{
		"https://api.hyperbolic.ai", "https://staging.example.com/api",
		"http://localhost:8080", "http://127.0.0.1:8080", "http://127.0.0.2", "http://[::1]:8080",
	} {
		t.Run(raw, func(t *testing.T) {
			if err := ValidateBaseURL(raw); err != nil {
				t.Fatalf("ValidateBaseURL() = %v", err)
			}
		})
	}
	for _, raw := range []string{
		"", "nope", "//api.hyperbolic.ai", "https:///missing-host",
		"http://api.hyperbolic.ai", "http://192.168.1.1", "http://[2001:db8::1]",
		"http://localhost.example.com", "ftp://localhost", "file://localhost/config",
	} {
		t.Run(raw, func(t *testing.T) {
			if _, err := New(raw, "secret"); err == nil {
				t.Fatal("constructed a client that could send credentials to an unsafe URL")
			}
		})
	}
}

func TestClientHeadersAndNoRetries(t *testing.T) {
	for _, key := range []string{"", "secret"} {
		t.Run("key="+key, func(t *testing.T) {
			requests := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				wantAuth := ""
				if key != "" {
					wantAuth = "Bearer " + key
				}
				if got := r.Header.Get("Authorization"); got != wantAuth {
					t.Errorf("Authorization = %q, want %q", got, wantAuth)
				}
				if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, "hyperbolic-cli hyperbolic-go/") {
					t.Errorf("User-Agent = %q", got)
				}
				w.WriteHeader(http.StatusServiceUnavailable)
			}))
			defer srv.Close()
			client, err := New(srv.URL, key)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Rentals.Options(context.Background()); err == nil {
				t.Fatal("expected API failure")
			}
			if requests != 1 {
				t.Errorf("sent %d requests, want one attempt per poll", requests)
			}
		})
	}
}

func TestCreateDoesNotReplayAfterRedirect(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/redirected" {
			t.Error("sent a second create request to the redirect target")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	c, err := New(srv.URL, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Rentals.Create(t.Context(), hyperbolic.CreateRentalParams{
		RentalType: hyperbolic.RentalTypeVirtualMachine,
		GPUCount:   1,
	})
	if !hyperbolic.IsOutcomeUnknown(err) {
		t.Errorf("Create() = %v, want unknown outcome", err)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("sent %d requests, want one", got)
	}
}

func TestUnreachable(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	addr := server.URL
	server.Close() // nothing listens there now, so the connection is refused

	c, err := New(addr, "secret")
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Rentals.ListActive(context.Background(), hyperbolic.ListActiveRentalsParams{})
	host, cause, ok := Unreachable(err)
	if !ok || host != strings.TrimPrefix(addr, "http://") || cause == nil {
		t.Fatalf("Unreachable(%v) = %q, %v, %t", err, host, cause, ok)
	}

	if _, _, ok := Unreachable(errors.New("HTTP 500")); ok {
		t.Error("an API error was reported as unreachable")
	}
}

package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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

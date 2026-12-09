package api

import (
	"context"
	"io"
	"net/http"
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
			if err := ValidateBaseURL(raw); err == nil {
				t.Fatal("accepted unsafe API URL")
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestUnsafeURLNeverSendsKey(t *testing.T) {
	client := New("http://remote.example.com", "secret")
	client.HTTP.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("unsafe request reached the transport")
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("[]"))}, nil
	})
	if _, err := client.RentalOptions(context.Background()); err == nil {
		t.Error("RentalOptions() accepted unsafe URL")
	}
	if err := client.VerifyKey(context.Background()); err == nil {
		t.Error("VerifyKey() accepted unsafe URL")
	}
}

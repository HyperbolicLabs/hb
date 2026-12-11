// Package client configures the shared Hyperbolic SDK for CLI requests.
package client

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
)

// New builds an SDK client with the CLI's timeout and product token.
func New(baseURL, apiKey string) (*hyperbolic.Client, error) {
	return hyperbolic.NewClient(apiKey,
		hyperbolic.WithBaseURL(baseURL),
		hyperbolic.WithUserAgent("hyperbolic-cli"),
		hyperbolic.WithHTTPClient(&http.Client{Timeout: 15 * time.Second}),
		// Availability calls fan out to providers. The polling loop owns retries.
		hyperbolic.WithRetryPolicy(hyperbolic.NoRetries()),
	)
}

// ValidateBaseURL uses the SDK's HTTPS policy, which permits HTTP only on loopback.
func ValidateBaseURL(raw string) error {
	_, err := New(raw, "")
	return err
}

// Unreachable reports whether err means the API could not be reached at all:
// no network, a failed DNS lookup, a refused connection, or a timeout. It
// returns the host hb tried and the network error behind it.
func Unreachable(err error) (host string, cause error, ok bool) {
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		return "", nil, false
	}
	var dnsErr *net.DNSError
	var opErr *net.OpError
	if !errors.As(urlErr.Err, &dnsErr) && !errors.As(urlErr.Err, &opErr) && !urlErr.Timeout() {
		return "", nil, false
	}
	if u, err := url.Parse(urlErr.URL); err == nil {
		host = u.Host
	}
	return host, urlErr.Err, true
}

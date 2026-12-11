// Package client configures the shared Hyperbolic SDK for CLI requests.
package client

import (
	"errors"
	"net/http"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
)

// New builds an SDK client with the CLI's timeout and product token.
func New(baseURL, apiKey string) (*hyperbolic.Client, error) {
	return hyperbolic.NewClient(apiKey,
		hyperbolic.WithBaseURL(baseURL),
		hyperbolic.WithUserAgent("hyperbolic-cli"),
		hyperbolic.WithHTTPClient(&http.Client{Timeout: 15 * time.Second, CheckRedirect: checkRedirect}),
		// Availability calls fan out to providers. The polling loop owns retries.
		hyperbolic.WithRetryPolicy(hyperbolic.NoRetries()),
	)
}

// A redirected mutation must not be sent a second time, even with SDK retries disabled.
func checkRedirect(_ *http.Request, via []*http.Request) error {
	if via[0].Method != http.MethodGet && via[0].Method != http.MethodHead {
		// Return a transport error so the SDK can classify a non-idempotent
		// operation as outcome unknown: the first server already got the request.
		return errors.New("refusing to follow a redirect after a mutation")
	}
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}

// ValidateBaseURL uses the SDK's HTTPS policy, which permits HTTP only on loopback.
func ValidateBaseURL(raw string) error {
	_, err := New(raw, "")
	return err
}

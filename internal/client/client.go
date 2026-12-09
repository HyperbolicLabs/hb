// Package client configures the shared Hyperbolic SDK for CLI requests.
package client

import (
	"net/http"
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

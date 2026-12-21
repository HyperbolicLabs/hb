// Package client configures the shared Hyperbolic SDK for CLI requests.
package client

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/oidc"
)

// New builds an SDK client with the CLI's timeout and product token.
func New(baseURL, apiKey string) (*hyperbolic.Client, error) {
	return newSDK(baseURL, apiKey, http.DefaultTransport)
}

func newSDK(baseURL, apiKey string, transport http.RoundTripper) (*hyperbolic.Client, error) {
	return hyperbolic.NewClient(apiKey,
		hyperbolic.WithBaseURL(baseURL),
		hyperbolic.WithUserAgent("hyperbolic-cli"),
		hyperbolic.WithHTTPClient(&http.Client{Timeout: 15 * time.Second, CheckRedirect: checkRedirect, Transport: accountCaptureTransport{transport}}),
		// Availability calls fan out to providers. The polling loop owns retries.
		hyperbolic.WithRetryPolicy(hyperbolic.NoRetries()),
	)
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	// A redirect must not change the destination of an authenticated request.
	// The session transport adds Authorization after net/http's redirect checks.
	first := via[0].URL
	if req.URL.Scheme != first.Scheme || req.URL.Host != first.Host || req.URL.User != nil {
		return errors.New("refusing to follow a redirect to a different API origin")
	}
	// Go can replay a POST on a 307 or 308 even when SDK retries are off.
	// The first server may have acted, so let the SDK report an unknown outcome.
	if via[0].Method != http.MethodGet && via[0].Method != http.MethodHead {
		return errors.New("refusing to follow a redirect after a mutation")
	}
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}

// ValidateBaseURL uses the SDK's HTTPS policy, which permits HTTP only on loopback.
func ValidateBaseURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return err
	}
	if u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery {
		return errors.New("API URL must not include credentials, a query, or a fragment")
	}
	_, err = New(raw, "")
	return err
}

// Unreachable reports whether err means the API could not be reached at all.
func Unreachable(err error) (host string, cause error, ok bool) {
	var failure *credentialError
	if errors.As(err, &failure) || errors.Is(err, oidc.ErrIssuerConnection) {
		return "", nil, false
	}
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

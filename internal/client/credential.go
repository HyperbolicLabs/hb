package client

import (
	"fmt"
	"net/http"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/config"
)

// Resolve builds the SDK client for the best available credential:
// HYPERBOLIC_API_KEY, then the saved API key, then the saved Clerk sign-in.
// It reports whether any credential was found so callers can keep their
// "no credential" guidance.
func Resolve(baseURL string) (*hyperbolic.Client, bool, error) {
	if err := ValidateBaseURL(baseURL); err != nil {
		return nil, false, fmt.Errorf("not a valid API URL: %w", err)
	}
	key, _, err := config.APIKey()
	if err != nil {
		return nil, false, err
	}
	if key != "" {
		c, err := New(baseURL, key)
		return c, true, err
	}
	s, err := config.LoadSession()
	if err != nil {
		return nil, false, err
	}
	if s == nil {
		c, err := New(baseURL, "")
		return c, false, err
	}
	c, err := newSDK(baseURL, "", sessionTransport{base: http.DefaultTransport, loginID: s.LoginID})
	return c, true, err
}

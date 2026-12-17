package client

import (
	"errors"
	"net/http"

	"github.com/HyperbolicLabs/hb/internal/session"
)

// credentialError means the API transport was never invoked. In particular,
// an issuer failure cannot make the outcome of a billable API write ambiguous.
type credentialError struct{ cause error }

func (e *credentialError) Error() string { return e.cause.Error() }
func (e *credentialError) Unwrap() error { return e.cause }

// RequestError removes the SDK's transport/unknown-outcome wrappers only for
// credential acquisition failures. Preserve every actual API error unchanged.
func RequestError(err error) error {
	var failure *credentialError
	if errors.As(err, &failure) {
		return failure
	}
	return err
}

// sessionTransport obtains a usable token before sending each request. It
// never replays a request, including when the API rejects the credential.
type sessionTransport struct {
	base    http.RoundTripper
	loginID string
}

func (t sessionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := session.Token(req.Context(), t.loginID)
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, &credentialError{cause: err}
	}
	sent := req.Clone(req.Context())
	sent.Header.Set("Authorization", "Bearer "+token)
	return t.base.RoundTrip(sent)
}

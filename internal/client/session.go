package client

import (
	"net/http"

	"github.com/HyperbolicLabs/hb/internal/session"
)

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
		return nil, err
	}
	sent := req.Clone(req.Context())
	sent.Header.Set("Authorization", "Bearer "+token)
	return t.base.RoundTrip(sent)
}

package config

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/naja-go/ophio"
	"github.com/naja-go/ophio/providers/confmap"
)

const (
	defaultOIDCIssuer   = "https://clerk.hyperbolic.ai"
	defaultOIDCClientID = "jMOVQY4RTU99ZJjb"
)

// Environment variables that override the saved OIDC settings.
const (
	EnvOIDCIssuer   = "HYPERBOLIC_OIDC_ISSUER"
	EnvOIDCClientID = "HYPERBOLIC_OIDC_CLIENT_ID"
)

// Session is the saved Clerk login. The issuer and public client ID are
// bound to the token pair at login, not re-resolved when using it later.
type Session struct {
	AccessToken  string     `json:"accessToken"`
	RefreshToken string     `json:"refreshToken"`
	ExpiresAt    int64      `json:"expiresAt"` // Unix seconds.
	Email        string     `json:"email,omitempty"`
	Subject      string     `json:"subject,omitempty"`
	Issuer       string     `json:"issuer"`
	ClientID     string     `json:"clientId"`
	Orgs         []OrgGrant `json:"orgs,omitempty"`
	OrgID        string     `json:"orgId,omitempty"`
}

// OrgGrant is one organization the user consented to at login.
type OrgGrant struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// OIDC resolves the issuer and client ID from production defaults, the saved
// file, then environment. Empty environment values do not override.
func OIDC() (issuer, clientID string, err error) {
	k := ophio.New(".")
	if err := k.Load(confmap.Provider(map[string]any{
		"oidcIssuer":   defaultOIDCIssuer,
		"oidcClientID": defaultOIDCClientID,
	}, "."), nil); err != nil {
		return "", "", err
	}
	persisted, err := loadFile()
	if err != nil {
		return "", "", err
	}
	if err := k.Merge(persisted); err != nil {
		return "", "", err
	}
	environ, err := loadEnv()
	if err != nil {
		return "", "", err
	}
	if err := k.Merge(environ); err != nil {
		return "", "", err
	}
	issuer, _ = k.Get("oidcIssuer").(string)
	clientID, _ = k.Get("oidcClientID").(string)
	return strings.TrimSpace(issuer), strings.TrimSpace(clientID), nil
}

// LoadSession returns the saved login, or nil when none is saved.
func LoadSession() (*Session, error) {
	k, err := loadFile()
	if err != nil {
		return nil, err
	}
	return readSession(k)
}

func readSession(k *ophio.Ophio) (*Session, error) {
	if !k.Exists("session") {
		return nil, nil
	}
	data, err := json.Marshal(k.Get("session"))
	if err != nil {
		return nil, err
	}
	var s Session
	if err := json.Unmarshal(data, &s); err != nil || (s.AccessToken == "" && s.RefreshToken == "") {
		return nil, nil
	}
	return &s, nil
}

// UpdateSession changes the saved login under the same lock as other config
// writes. Returning nil removes it; returning the original pointer leaves it
// unchanged. Refresh holds this lock through exchange and persistence.
func UpdateSession(ctx context.Context, update func(*Session) (*Session, error)) error {
	return updateFile(ctx, func(k *ophio.Ophio) (bool, error) {
		old, err := readSession(k)
		if err != nil {
			return false, err
		}
		next, err := update(old)
		if err != nil {
			return false, err
		}
		if next == nil {
			changed := k.Exists("session")
			k.Delete("session")
			return changed, nil
		}
		if next == old {
			return false, nil
		}
		data, err := json.Marshal(next)
		if err != nil {
			return false, err
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			return false, err
		}
		return true, k.Set("session", m)
	})
}

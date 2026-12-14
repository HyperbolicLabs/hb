package config

import (
	"encoding/json"
	"os"
	"testing"
)

func TestOIDCDefaultsToProduction(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(EnvOIDCIssuer, "  ")
	t.Setenv(EnvOIDCClientID, "")

	issuer, id, err := OIDC()
	if err != nil || issuer != "https://clerk.hyperbolic.ai" || id != "jMOVQY4RTU99ZJjb" {
		t.Fatalf("OIDC() = %q, %q, %v", issuer, id, err)
	}
}

func TestSessionWritesPreserveSavedSettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(EnvAPIKey, "env-key")
	t.Setenv(EnvOIDCIssuer, "  ")
	t.Setenv(EnvOIDCClientID, "env-client")
	path := writeFixture(t, `{"apiKey":"saved-key","oidcIssuer":"https://issuer.example","oidcClientID":"saved-client","extra":{"enabled":true}}`)
	issuer, id, err := OIDC()
	if err != nil || issuer != "https://issuer.example" || id != "env-client" {
		t.Fatalf("OIDC() = %q, %q, %v", issuer, id, err)
	}
	s := &Session{AccessToken: "access", RefreshToken: "refresh", Issuer: issuer, ClientID: id}
	if err := UpdateSession(t.Context(), func(*Session) (*Session, error) { return s, nil }); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("saved session config is not private: %v, %v", info, err)
	}
	checkFile := func(haveSession bool) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var saved struct {
			APIKey   string          `json:"apiKey"`
			ClientID string          `json:"oidcClientID"`
			Extra    map[string]bool `json:"extra"`
			Session  *Session        `json:"session"`
		}
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		if saved.APIKey != "saved-key" || saved.ClientID != "saved-client" || !saved.Extra["enabled"] || (saved.Session != nil) != haveSession {
			t.Fatal("session write changed unrelated settings or did not update the session")
		}
	}
	checkFile(true)
	if err := UpdateSession(t.Context(), func(*Session) (*Session, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	checkFile(false)
}

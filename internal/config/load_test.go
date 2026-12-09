package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"
)

func writeFixture(t *testing.T, body string) string {
	t.Helper()
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAPIURLPrecedence(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(EnvAPIURL, "")
	if got, err := APIURL(nil); got != hyperbolic.DefaultBaseURL || err != nil {
		t.Fatalf("default URL = %q, %v", got, err)
	}
	writeFixture(t, `{"apiURL":"https://file.example.com","apiKey":"file-key"}`)
	if got, err := APIURL(nil); got != "https://file.example.com" || err != nil {
		t.Fatalf("file URL = %q, %v", got, err)
	}

	cmd := &naja.Command{Use: "test"}
	var flagValue string
	AddAPIURLFlag(cmd, &flagValue)
	// Resolve environment at execution time, not when constructing commands.
	t.Setenv(EnvAPIURL, " https://env.example.com ")
	if got, err := ResolveAPIURL(cmd, flagValue); got != "https://env.example.com" || err != nil {
		t.Fatalf("env URL = %q, %v", got, err)
	}
	if err := cmd.Flags().Set("api-url", "https://flag.example.com"); err != nil {
		t.Fatal(err)
	}
	if got, err := ResolveAPIURL(cmd, flagValue); got != "https://flag.example.com" || err != nil {
		t.Fatalf("flag URL = %q, %v", got, err)
	}
}

func TestEmptyEnvironmentDoesNotMaskSavedKey(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeFixture(t, `{"apiKey":" saved-key "}`)
	for _, value := range []string{"", "  \n"} {
		t.Setenv(EnvAPIKey, value)
		key, source, err := APIKey()
		if key != "saved-key" || source != SourceFile || err != nil {
			t.Fatalf("APIKey() = %q, %v, %v", key, source, err)
		}
	}
}

func TestKeyWritesPreserveFileSettingsWithoutPersistingOverrides(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(EnvAPIKey, "env-secret")
	t.Setenv(EnvAPIURL, "https://env.example.com")
	path := writeFixture(t, `{"apiURL":"https://file.example.com","extra":{"value":true}}`)
	if err := SaveKey("saved-secret"); err != nil {
		t.Fatal(err)
	}
	if key, source, err := APIKey(); key != "env-secret" || source != SourceEnv || err != nil {
		t.Fatalf("effective key = %q, %v, %v", key, source, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved["apiKey"] != "saved-secret" || saved["apiURL"] != "https://file.example.com" || saved["extra"] == nil {
		t.Fatalf("unexpected persisted config: %s", data)
	}
	if strings.Contains(string(data), "env-") {
		t.Fatalf("persisted environment override: %s", data)
	}
	if removed, err := RemoveKey(); !removed || err != nil {
		t.Fatalf("RemoveKey() = %v, %v", removed, err)
	}
	if key, err := LoadKey(); key != "" || err != nil {
		t.Fatalf("saved key after removal = %q, %v", key, err)
	}
	t.Setenv(EnvAPIURL, "")
	if got, err := APIURL(nil); got != "https://file.example.com" || err != nil {
		t.Fatalf("removing key lost saved URL: %q, %v", got, err)
	}
}

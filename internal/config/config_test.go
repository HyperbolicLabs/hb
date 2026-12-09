package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got, _ := Path(); got != filepath.Join("/xdg", "hyperbolic", "config.json") {
		t.Errorf("Path() = %q", got)
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/home/me")
	if got, _ := Path(); got != filepath.Join("/home/me", ".config", "hyperbolic", "config.json") {
		t.Errorf("Path() = %q", got)
	}
}

func TestKeyRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(EnvAPIKey, "")

	if key, err := LoadKey(); key != "" || err != nil {
		t.Fatalf("LoadKey() before saving = %q, %v", key, err)
	}
	if removed, err := RemoveKey(); removed || err != nil {
		t.Fatalf("RemoveKey() before saving = %v, %v", removed, err)
	}

	// Saving must tighten a file that already existed with loose permissions.
	path, _ := Path()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveKey("secret"); err != nil {
		t.Fatalf("SaveKey() = %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("file mode = %o, want 600", perm)
	}

	if key, source, err := APIKey(); key != "secret" || source != SourceFile || err != nil {
		t.Errorf("APIKey() = %q, %v, %v", key, source, err)
	}
	t.Setenv(EnvAPIKey, " from-env ")
	if key, source, _ := APIKey(); key != "from-env" || source != SourceEnv {
		t.Errorf("APIKey() with env = %q, %v", key, source)
	}

	if removed, err := RemoveKey(); !removed || err != nil {
		t.Errorf("RemoveKey() = %v, %v", removed, err)
	}
}

func TestLoadKeyIgnoresUnparseableFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, _ := Path()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if key, err := LoadKey(); key != "" || err != nil {
		t.Errorf("LoadKey() = %q, %v", key, err)
	}
}

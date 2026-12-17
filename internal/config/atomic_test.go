package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveKeyReplacesInsteadOfWritingPermissiveFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	const original = `{"apiKey":"old-key"}`
	path := writeFixture(t, original)
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	// Keep a reference to the original inode. An in-place write would expose
	// the new secret through this world-readable link even after chmod.
	oldPath := filepath.Join(t.TempDir(), "old-config.json")
	if err := os.Link(path, oldPath); err != nil {
		t.Fatal(err)
	}
	if err := SaveKey("new-secret"); err != nil {
		t.Fatal(err)
	}
	oldData, err := os.ReadFile(oldPath)
	if err != nil || string(oldData) != original {
		t.Fatalf("original inode was modified: %q, %v", oldData, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("replacement mode = %o, want 600", info.Mode().Perm())
	}
	if key, err := LoadKey(); key != "new-secret" || err != nil {
		t.Fatalf("replacement key = %q, %v", key, err)
	}
	assertNoTemporaryFiles(t, filepath.Dir(path))
}

func TestSaveKeyReplacesSymlinkWithoutWritingTarget(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	target := filepath.Join(t.TempDir(), "target.json")
	const original = `{"apiKey":"old-key"}`
	if err := os.WriteFile(target, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := SaveKey("new-secret"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != original {
		t.Fatalf("symlink target was modified: %q, %v", data, err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("replacement is not a regular file: %v, %v", info, err)
	}
}

func TestFailedAtomicReplacementCleansUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	// Force rename to fail after creating and writing the private temp file.
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(path, "untouched")
	if err := os.WriteFile(sentinel, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeConfig(path, []byte(`{"apiKey":"secret"}`)); err == nil {
		t.Fatal("expected replacement failure")
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "original" {
		t.Fatalf("replacement failure damaged destination: %q, %v", data, err)
	}
	assertNoTemporaryFiles(t, filepath.Dir(path))
}

func TestReadersSeeCompleteConfigDuringReplacement(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := writeFixture(t, `{"apiKey":"initial","extra":true}`)
	done := make(chan struct{})
	ready := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		first := true
		for {
			select {
			case <-done:
				result <- nil
				return
			default:
			}
			data, err := os.ReadFile(path)
			if err == nil {
				var saved map[string]any
				err = json.Unmarshal(data, &saved)
				if err == nil && (saved["apiKey"] == nil || saved["extra"] != true) {
					err = fmt.Errorf("incomplete config: %s", data)
				}
			}
			if first {
				close(ready)
				first = false
			}
			if err != nil {
				result <- err
				return
			}
		}
	}()
	<-ready
	for i := range 20 {
		if err := SaveKey(fmt.Sprintf("secret-%d", i)); err != nil {
			t.Error(err)
			break
		}
	}
	close(done)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	assertNoTemporaryFiles(t, filepath.Dir(path))
}

func assertNoTemporaryFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != "config.json" && entry.Name() != configLockName {
			t.Errorf("temporary file left behind: %s", entry.Name())
		}
	}
}

package sshkey

import (
	"crypto/ed25519"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestReadSeparatesKeyMaterialFromComment(t *testing.T) {
	key, err := ssh.NewPublicKey(ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize)).Public())
	if err != nil {
		t.Fatal(err)
	}
	plain := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	line := plain + " user@laptop"
	path := filepath.Join(t.TempDir(), "test.pub")
	if err := os.WriteFile(path, []byte(line+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Line != line || got.Canonical != plain || got.Fingerprint != ssh.FingerprintSHA256(key) {
		t.Error("expected the original line for explicit imports and a comment-free key for rentals")
	}
}

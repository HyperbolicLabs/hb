package sshkey_test

import (
	"crypto/ed25519"
	"encoding/pem"
	"net/http"
	"strings"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
	"golang.org/x/crypto/ssh"
)

func testKey(t *testing.T) (line, fingerprint string) {
	t.Helper()
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	pub, err := ssh.NewPublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))) + " cli-test-key", ssh.FingerprintSHA256(pub)
}

func TestSSHKeyAddRejectsNonPublicKeyFiles(t *testing.T) {
	setConfig(t, hyperbolictest.DefaultAPIKey)
	srv, _ := unexpectedRequestServer(t)
	public, _ := testKey(t)
	private, err := ssh.MarshalPrivateKey(ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize)), "private-test-key")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, text, want string
	}{
		{"private", string(pem.EncodeToMemory(private)), "expected one OpenSSH public key"},
		{"wrong type", strings.Replace(public, "ssh-ed25519", "ssh-rsa", 1), "expected one OpenSSH public key"},
		{"invalid wire data", "ssh-ed25519 aW52YWxpZA== invalid-wire-test-key", "expected one OpenSSH public key"},
		{"multiple keys", public + "\n" + public, "expected one OpenSSH public key"},
		{"malformed prefix", "not a key\n" + public, "expected one OpenSSH public key"},
		{"with options", "restrict " + public, "expected one OpenSSH public key"},
		{"empty", "", "expected one OpenSSH public key"},
		{"oversize", public + strings.Repeat("a", 16384), "too large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := run(t, "add", writeKeyFile(t, tc.text), "--api-url", srv.URL)
			requireFailure(t, result, tc.want)
			requireNoKeyLeak(t, result, tc.text)
		})
	}
}

func TestSSHKeyAddDoesNotEchoAPIErrorDetails(t *testing.T) {
	setConfig(t, hyperbolictest.DefaultAPIKey)
	srv := hyperbolictest.NewServer(t)
	public, _ := testKey(t)
	srv.InjectFault(hyperbolictest.Fault{Method: http.MethodPost, Path: hyperbolictest.PathSSHKeys,
		Status: http.StatusBadRequest, Message: "rejected submitted key: " + public})
	result := run(t, "add", writeKeyFile(t, public), "--api-url", srv.URL, "--output", "json")
	requireFailure(t, result, "HTTP 400")
	requireNoKeyLeak(t, result, public)
	if status := hyperbolic.StatusCode(result.err); status != http.StatusBadRequest || hyperbolic.IsOutcomeUnknown(result.err) {
		t.Fatalf("expected definite HTTP 400; got %v", result.err)
	}
	if count := srv.Requests(http.MethodPost, hyperbolictest.PathSSHKeys); count != 1 {
		t.Fatalf("create requests = %d, want 1", count)
	}
}

func TestSSHKeyAddUnknownOutcomeReconcilesByFingerprint(t *testing.T) {
	setConfig(t, hyperbolictest.DefaultAPIKey)
	srv := hyperbolictest.NewServer(t)
	public, fingerprint := testKey(t)
	srv.InjectFault(hyperbolictest.Fault{Method: http.MethodPost, Path: hyperbolictest.PathSSHKeys,
		Status: http.StatusInternalServerError, AfterCommit: true, Message: "failure after saving " + public})
	result := run(t, "add", writeKeyFile(t, public), "--api-url", srv.URL, "--output", "json")
	requireFailure(t, result, "may have taken effect")
	if !hyperbolic.IsOutcomeUnknown(result.err) || !strings.Contains(result.err.Error(), "`hb ssh-key list`") || !strings.Contains(result.err.Error(), fingerprint) {
		t.Errorf("expected SDK outcome uncertainty and reconciliation by fingerprint, got %v", result.err)
	}
	requireNoKeyLeak(t, result, public)
	if count := srv.Requests(http.MethodPost, hyperbolictest.PathSSHKeys); count != 1 {
		t.Fatalf("create requests = %d, want 1", count)
	}
	if count := srv.Requests(http.MethodGet, hyperbolictest.PathSSHKeys); count != 0 {
		t.Fatalf("add made %d spontaneous reads", count)
	}
	list := run(t, "list", "--api-url", srv.URL)
	requireSuccess(t, list)
	if !strings.Contains(list.out, fingerprint) {
		t.Errorf("key committed but its fingerprint was not found: %q", list.out)
	}
}

func requireNoKeyLeak(t *testing.T, result commandResult, material string) {
	t.Helper()
	text := result.err.Error() + result.diag + result.out
	for _, token := range strings.Fields(material) {
		if len(token) > 12 && strings.Contains(text, token) {
			t.Fatal("a key fragment appeared in command output")
		}
	}
}

package rent

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"

	"github.com/HyperbolicLabs/hb/internal/rentalcmd/rentaltest"
)

func rentKeyFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "id_ed25519.pub")
	if err := os.WriteFile(path, []byte(text+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertNoRentWrites(t *testing.T, srv *hyperbolictest.Server) {
	t.Helper()
	keys := srv.Requests(http.MethodPost, hyperbolictest.PathSSHKeys)
	rentals := srv.Requests(http.MethodPost, hyperbolictest.PathRentals)
	if keys != 0 || rentals != 0 {
		t.Errorf("wrote %d SSH keys and %d rentals, want no writes", keys, rentals)
	}
}

func TestRentRequiresAKeyWhenNoneIsSaved(t *testing.T) {
	srv := rentaltest.NewServer(t)
	if _, err := srv.Client(t).SSHKeys.Delete(t.Context(), hyperbolic.DeleteSSHKeyParams{ID: srv.SSHKeys()[0].ID}); err != nil {
		t.Fatal(err)
	}
	got := rentaltest.Run(t.Context(), NewRentCmd(), "h100", "--yes")
	if got.Err == nil || !strings.Contains(got.Err.Error(), "--ssh-key FILE.pub") || got.Stdout != "" {
		t.Fatalf("rent = %+v; want instructions to supply an SSH public key", got)
	}
	assertNoRentWrites(t, srv)

	got = rentaltest.Run(t.Context(), NewRentCmd(), "h100", "--yes", "--ssh-key", rentKeyFile(t, testPublicKey))
	if got.Err != nil {
		t.Fatal(got.Err)
	}
	r := onlyRental(t, srv)
	if ids := srv.RentalSSHKeyIDs(r.RentalID); len(ids) != 1 || ids[0] != srv.SSHKeys()[0].ID {
		t.Errorf("authorized keys = %v; want only the newly saved key", ids)
	}
}

func TestRentDoesNotGuessAmongSavedSSHKeys(t *testing.T) {
	srv := rentaltest.NewServer(t)
	first := srv.SSHKeys()[0]
	srv.AddSSHKey(testPublicKey, "second")
	for _, tc := range []struct {
		flags []string
		want  string
	}{
		{nil, "multiple SSH keys are saved"},
		{[]string{"--ssh-key-id", "99999"}, "is not saved on this account"},
	} {
		got := rentaltest.Run(t.Context(), NewRentCmd(), append([]string{"h100", "--yes"}, tc.flags...)...)
		if got.Err == nil || !strings.Contains(got.Err.Error(), tc.want) || !strings.Contains(got.Err.Error(), "hb ssh-key list") {
			t.Errorf("rent = %+v, want %q and account key listing hint", got, tc.want)
		}
	}
	assertNoRentWrites(t, srv)

	got := rentaltest.Run(t.Context(), NewRentCmd(), "h100", "--yes", "--ssh-key-id", fmt.Sprint(first.ID))
	if got.Err != nil {
		t.Fatal(got.Err)
	}
	r := onlyRental(t, srv)
	if ids := srv.RentalSSHKeyIDs(r.RentalID); len(ids) != 1 || ids[0] != first.ID {
		t.Errorf("authorized keys = %v, want only the explicitly selected older key %d", ids, first.ID)
	}
	if expected := fmt.Sprintf("Authorize saved SSH key ID %d (\"default\")", first.ID); !strings.Contains(got.Stderr, expected) {
		t.Errorf("stderr = %q, want %q", got.Stderr, expected)
	}
}

func TestRentRequiresIDWhenPublicKeyMatchesMultipleSavedKeys(t *testing.T) {
	srv := rentaltest.NewServer(t)
	srv.AddSSHKey(testPublicKey, "laptop")
	srv.AddSSHKey(strings.Replace(testPublicKey, "me@laptop", "someone@else", 1), "another copy")
	got := rentaltest.Run(t.Context(), NewRentCmd(), "h100", "--yes", "--ssh-key", rentKeyFile(t, testPublicKey))
	if got.Err == nil || !strings.Contains(got.Err.Error(), "more than one saved SSH key matches") || !strings.Contains(got.Err.Error(), "--ssh-key-id") {
		t.Fatalf("rent = %+v, want a key ambiguity error", got)
	}
	assertNoRentWrites(t, srv)
}

func TestRentRejectsInvalidPublicKeyBeforeRequests(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
	}{
		{"malformed base64", "ssh-ed25519 ????"},
		{"private key", "-----BEGIN OPENSSH PRIVATE KEY-----\nsecret"},
		{"multiple keys", testPublicKey + "\n" + testPublicKey},
		{"authorized keys options", `command="id" ` + testPublicKey},
		{"wrong algorithm", strings.Replace(testPublicKey, "ssh-ed25519", "ssh-rsa", 1)},
		{"oversized file", testPublicKey + strings.Repeat("x", 16384)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := rentaltest.NewServer(t)
			got := rentaltest.Run(t.Context(), NewRentCmd(), "h100", "--yes", "--ssh-key", rentKeyFile(t, tc.file))
			if got.Err == nil || !strings.Contains(got.Err.Error(), "--ssh-key:") || strings.Contains(got.Err.Error(), tc.file) || rentaltest.Requests(srv) != 0 {
				t.Fatalf("rent = %+v; requests = %d; want invalid key error without exposing file contents or calling the API", got, rentaltest.Requests(srv))
			}
		})
	}
}

func TestRentDoesNotCreateRentalAfterUnknownSSHKeySave(t *testing.T) {
	srv := rentaltest.NewServer(t)
	srv.InjectFault(hyperbolictest.Fault{Method: http.MethodPost, Path: hyperbolictest.PathSSHKeys, Status: http.StatusBadGateway, AfterCommit: true})
	got := rentaltest.Run(t.Context(), NewRentCmd(), "h100", "--yes", "--ssh-key", rentKeyFile(t, testPublicKey))
	if !hyperbolic.IsOutcomeUnknown(got.Err) || got.Stdout != "" ||
		!strings.Contains(got.Err.Error(), "no rental was requested") || !strings.Contains(got.Err.Error(), "hb ssh-key list") {
		t.Fatalf("rent = %+v, want unknown key-save outcome with a reconciliation hint", got)
	}
	if n := srv.Requests(http.MethodPost, hyperbolictest.PathSSHKeys); n != 1 {
		t.Errorf("sent %d key create requests, want exactly one", n)
	}
	if n := srv.Requests(http.MethodPost, hyperbolictest.PathRentals); n != 0 {
		t.Errorf("sent %d rental create requests, want no rental purchase after unknown key save", n)
	}
}

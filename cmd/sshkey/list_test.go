package sshkey_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
)

func TestSSHKeyAccountLifecycle(t *testing.T) {
	setConfig(t, hyperbolictest.DefaultAPIKey)
	srv := hyperbolictest.NewServer(t)
	public, fingerprint := testKey(t)
	keyFile := writeKeyFile(t, public+"\r\n")

	added := decode[hyperbolic.SSHKey](t, run(t, "add", keyFile, "--name", "laptop", "--api-url", srv.URL, "--output", "json"))
	if added.ID <= 0 || added.Name.GetOrEmpty() != "laptop" || added.PublicKey != public {
		t.Fatalf("added = %+v", added)
	}
	id := strconv.Itoa(added.ID)
	duplicate := run(t, "add", keyFile, "--api-url", srv.URL)
	requireFailure(t, duplicate, "public key already exists")
	requireNoKeyLeak(t, duplicate, public)

	rental, err := srv.Client(t).Rentals.Create(t.Context(), hyperbolic.CreateRentalParams{
		RentalType: hyperbolic.RentalTypeVirtualMachine, GPUType: hyperbolic.Ptr("h100"), GPUCount: 1,
		Region: hyperbolic.Ptr("us-central-1"), SSHPublicKeyID: &added.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	listed := decode[[]hyperbolic.SSHKeyWithLiveRentalCount](t, run(t, "list", "--api-url", srv.URL, "--output", "json"))
	if len(listed) != 2 || listed[1].ID != added.ID || listed[1].LiveRentalCount != 1 {
		t.Fatalf("account list = %+v", listed)
	}

	forRental := decode[[]hyperbolic.SSHKey](t, run(t, "list", "--rental", rental.RentalID, "--api-url", srv.URL, "--output", "json"))
	if len(forRental) != 1 || forRental[0].ID != added.ID {
		t.Fatalf("rental list = %+v, want only added key", forRental)
	}
	for _, args := range [][]string{{"list"}, {"list", "--rental", rental.RentalID}} {
		result := run(t, append(args, "--api-url", srv.URL)...)
		requireSuccess(t, result)
		if !strings.Contains(result.out, fingerprint) || strings.Contains(result.out, public) {
			t.Errorf("human list should show fingerprint and not the full key: %q", result.out)
		}
	}

	renamed := decode[hyperbolic.SSHKey](t, run(t, "rename", id, "--name", "workstation", "--api-url", srv.URL, "--output", "json"))
	if renamed.ID != added.ID || renamed.Name.GetOrEmpty() != "workstation" || renamed.PublicKey != added.PublicKey {
		t.Fatalf("renamed = %+v", renamed)
	}
	requireFailure(t, run(t, "remove", id, "--yes", "--api-url", srv.URL), "attached to a live rental")
	if _, err := srv.Client(t).Rentals.DetachSSHKey(t.Context(), hyperbolic.DetachSSHKeyParams{RentalID: rental.RentalID, SSHPublicKeyID: added.ID}); err != nil {
		t.Fatal(err)
	}
	removed := decode[hyperbolic.DeletedSSHKey](t, run(t, "remove", id, "--yes", "--api-url", srv.URL, "--output", "json"))
	if removed.ID != added.ID {
		t.Fatalf("removed = %+v", removed)
	}
	if requests := srv.Requests(http.MethodPost, hyperbolictest.PathSSHKeyDelete); requests != 2 {
		t.Fatalf("delete requests = %d, want 2", requests)
	}
}

func TestSSHKeyListEmptyJSONArray(t *testing.T) {
	setConfig(t, hyperbolictest.DefaultAPIKey)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || (r.URL.Path != "/v2/ssh-keys" && r.URL.Path != "/v2/ssh-keys/rental") {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		// The SDK can return a nil slice for a valid empty response.
		if r.URL.Path == "/v2/ssh-keys/rental" {
			_, _ = w.Write([]byte("null"))
			return
		}
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	for _, args := range [][]string{{"list"}, {"list", "--rental", "rnt_test"}} {
		result := run(t, append(args, "--api-url", srv.URL, "--output", "json")...)
		requireSuccess(t, result)
		if got := strings.TrimSpace(result.out); got != "[]" {
			t.Errorf("%v = %q, want []", args, got)
		}
	}
}

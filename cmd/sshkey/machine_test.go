package sshkey_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
)

const pathRentalLookup = "/v2/on-demand/rental"

func TestSSHKeyAttachAndDetachEligibleMachine(t *testing.T) {
	setConfig(t, hyperbolictest.DefaultAPIKey)
	for _, tc := range []struct {
		verb, path, human, status string
	}{
		{"attach", hyperbolictest.PathAttachSSHKey, "Attached SSH key 42 to machine", "Pending"},
		{"detach", hyperbolictest.PathDetachSSHKey, "Detached SSH key 42 from machine", "Running"},
	} {
		t.Run(tc.verb, func(t *testing.T) {
			var reads, writes atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if got := r.Header.Get("Authorization"); got != "Bearer "+hyperbolictest.DefaultAPIKey {
					t.Errorf("request used unexpected Authorization: %q", got)
				}
				switch {
				case r.Method == http.MethodGet && r.URL.Path == pathRentalLookup:
					reads.Add(1)
					if id := r.URL.Query().Get("rentalId"); id != "rnt_test" {
						t.Errorf("machine lookup ID = %q, want rnt_test", id)
					}
					_, _ = fmt.Fprintf(w, `{"state":"active","rental":{"rentalId":"rnt_test","rentalType":"virtual-machine","status":%q,"supportsSshKeyUpdates":true}}`, tc.status)
				case r.Method == http.MethodPost && r.URL.Path == tc.path:
					if n := writes.Add(1); reads.Load() != n {
						t.Error("mutation ran before eligibility check")
					}
					var params hyperbolic.AttachSSHKeyParams // attach and detach share the same wire fields
					if err := json.NewDecoder(r.Body).Decode(&params); err != nil || params.RentalID != "rnt_test" || params.SSHPublicKeyID != 42 {
						t.Errorf("machine mutation params = %+v, decode error = %v", params, err)
					}
					_, _ = w.Write([]byte(`{"success":true}`))
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusInternalServerError)
				}
			}))
			defer srv.Close()
			args := []string{tc.verb, "42", "--machine", "rnt_test", "--api-url", srv.URL}
			if tc.verb == "detach" {
				args = append(args, "--yes")
			}
			result := run(t, args...)
			requireSuccess(t, result)
			if !strings.Contains(result.out, tc.human) || !strings.Contains(result.out, "rnt_test") {
				t.Fatalf("unexpected human output: %q", result.out)
			}
			resultJSON := decode[struct {
				ID       int    `json:"id"`
				RentalID string `json:"rentalId"`
				Success  bool   `json:"success"`
			}](t, run(t, append(args, "--json")...))
			if resultJSON.ID != 42 || resultJSON.RentalID != "rnt_test" || !resultJSON.Success {
				t.Fatalf("unexpected JSON output: %+v", resultJSON)
			}
			if gotReads, gotWrites := reads.Load(), writes.Load(); gotReads != 2 || gotWrites != 2 {
				t.Fatalf("API calls: reads = %d, writes = %d; want one of each per execution", gotReads, gotWrites)
			}
		})
	}
}

func TestSSHKeyMachineEligibilityAndFailedWrites(t *testing.T) {
	setConfig(t, hyperbolictest.DefaultAPIKey)
	const eligible = `{"state":"active","rental":{"rentalType":"virtual-machine","status":"Running","supportsSshKeyUpdates":true}}`
	for _, tc := range []struct {
		name, lookup, want string
		writeStatus        int
		writeBody          string
	}{
		{"unknown", `null`, "not found", 0, ""},
		{"ended", `{"state":"terminated","rental":{}}`, "running or pending", 0, ""},
		{"failed", `{"state":"active","rental":{"status":"Failed","rentalType":"virtual-machine","supportsSshKeyUpdates":true}}`, "running or pending", 0, ""},
		{"bare metal", `{"state":"active","rental":{"status":"Running","rentalType":"bare-metal","supportsSshKeyUpdates":true}}`, "virtual machine", 0, ""},
		{"no support", `{"state":"active","rental":{"status":"Running","rentalType":"virtual-machine","supportsSshKeyUpdates":false}}`, "does not support SSH key updates", 0, ""},
		{"server refuses", eligible, "SSH keys cannot be changed on this rental", 400, `{"message":"SSH keys cannot be changed on this rental"}`},
		{"transient failure", eligible, "503", 503, `{"message":"unavailable"}`},
		{"not acknowledged", eligible, "API did not acknowledge", 200, `{"success":false}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet && r.URL.Path == pathRentalLookup {
					_, _ = w.Write([]byte(tc.lookup))
					return
				}
				writes.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != hyperbolictest.PathDetachSSHKey || tc.writeStatus == 0 {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				w.WriteHeader(tc.writeStatus)
				_, _ = w.Write([]byte(tc.writeBody))
			}))
			defer srv.Close()
			requireFailure(t, run(t, "detach", "42", "--machine", "rnt_test", "--yes", "--api-url", srv.URL), tc.want)
			var wantWrites int32
			if tc.writeStatus != 0 {
				wantWrites = 1
			}
			if got := writes.Load(); got != wantWrites {
				t.Fatalf("writes = %d, want %d", got, wantWrites)
			}
		})
	}
}

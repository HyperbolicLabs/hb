package compute

import (
	"strings"
	"testing"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/config"
)

func TestComputeCommandsRejectBadConfigBeforeDoingWork(t *testing.T) {
	commands := []struct {
		name string
		new  func() *naja.Command
		args []string
	}{
		{"rent", NewRentCmd, []string{"h100", "--yes"}},
		{"ls", NewLsCmd, nil},
		{"show", NewShowCmd, []string{"rnt_x"}},
		{"wait", NewWaitCmd, []string{"rnt_x"}},
		{"terminate", NewTerminateCmd, []string{"rnt_x", "--yes"}},
		{"terminate without yes", NewTerminateCmd, []string{"rnt_x"}},
		{"ssh", NewSSHCmd, []string{"rnt_x"}},
		{"cp", NewCpCmd, []string{"a", "rnt_x:b"}},
		{"exec", NewExecCmd, []string{"rnt_x", "true"}},
		{"forward", NewForwardCmd, []string{"rnt_x", "8000"}},
	}
	for _, tc := range commands {
		for _, badConfig := range []struct {
			name, want string
			unsafeURL  string
		}{
			{"unsafe URL", "refusing plaintext base URL", "http://api.example.test"},
			{"no key", "compute commands require an API key: run `hb account key set`", ""},
		} {
			t.Run(tc.name+" "+badConfig.name, func(t *testing.T) {
				srv := newRentalServer(t)
				log := fakeSSH(t)
				url := srv.URL
				if badConfig.unsafeURL != "" {
					url = badConfig.unsafeURL
				} else {
					t.Setenv(config.EnvAPIKey, "")
				}
				cmd := tc.new()
				cmd.SetIn(forbiddenInput{t: t})
				// Flags go before positionals to keep exec's remote arguments untouched.
				args := append([]string{"--api-url", url}, tc.args...)
				got := runCompute(t.Context(), cmd, args...)
				if got.err == nil || !strings.Contains(got.err.Error(), badConfig.want) {
					t.Fatalf("error = %v, want %q", got.err, badConfig.want)
				}
				if n, ssh := rentalRequests(srv), loggedArgs(t, log); n != 0 || got.stdout != "" || ssh != nil {
					t.Fatalf("ran before refusing: requests=%d stdout=%q ssh=%q", n, got.stdout, ssh)
				}
			})
		}
	}
}

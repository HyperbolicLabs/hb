package cmd_test

import (
	"strings"
	"testing"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd/cp"
	"github.com/HyperbolicLabs/hb/cmd/exec"
	"github.com/HyperbolicLabs/hb/cmd/forward"
	"github.com/HyperbolicLabs/hb/cmd/rent"
	"github.com/HyperbolicLabs/hb/cmd/ssh"
	"github.com/HyperbolicLabs/hb/cmd/status"
	"github.com/HyperbolicLabs/hb/cmd/terminate"
	"github.com/HyperbolicLabs/hb/cmd/wait"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/rentalcmd/rentaltest"
)

func TestRentalCommandsRejectBadConfigBeforeDoingWork(t *testing.T) {
	commands := []struct {
		name string
		new  func() *naja.Command
		args []string
	}{
		{"rent", rent.NewRentCmd, []string{"h100", "--yes"}},
		{"status list", status.NewStatusCmd, nil},
		{"status detail", status.NewStatusCmd, []string{"rnt_x"}},
		{"wait", wait.NewWaitCmd, []string{"rnt_x"}},
		{"terminate", terminate.NewTerminateCmd, []string{"rnt_x", "--yes"}},
		{"ssh", ssh.NewSSHCmd, []string{"rnt_x"}},
		{"cp", cp.NewCpCmd, []string{"a", "rnt_x:b"}},
		{"exec", exec.NewExecCmd, []string{"rnt_x", "true"}},
		{"forward", forward.NewForwardCmd, []string{"rnt_x", "8000"}},
	}
	for _, tc := range commands {
		for _, badConfig := range []struct {
			name, want string
			flags      []string
		}{
			{"unsafe URL", "refusing plaintext", []string{"--api-url", "http://remote.example.com"}},
			{"no key", "rentals need an API key: run `hb account key set`", nil},
		} {
			t.Run(tc.name+" "+badConfig.name, func(t *testing.T) {
				srv := rentaltest.NewServer(t)
				log := fakeSSH(t)
				if len(badConfig.flags) == 0 {
					t.Setenv(config.EnvAPIKey, "")
				}
				cmd := tc.new()
				cmd.SetIn(rentaltest.ForbiddenInput{T: t})
				// Flags go before positionals to keep exec's remote arguments untouched.
				args := append(badConfig.flags, tc.args...)
				got := rentaltest.Run(t.Context(), cmd, args...)
				if got.Err == nil || !strings.Contains(got.Err.Error(), badConfig.want) {
					t.Fatalf("error = %v, want %q", got.Err, badConfig.want)
				}
				if n := rentaltest.Requests(srv); n != 0 || got.Stdout != "" || loggedArgs(t, log) != nil {
					t.Fatalf("ran before refusing: requests=%d stdout=%q", n, got.Stdout)
				}
			})
		}
	}
}

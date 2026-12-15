package cmd_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd/cp"
	"github.com/HyperbolicLabs/hb/cmd/exec"
	"github.com/HyperbolicLabs/hb/cmd/forward"
	"github.com/HyperbolicLabs/hb/cmd/ssh"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/rentalcmd/rentaltest"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
)

// containsRun reports whether want appears in args as consecutive elements.
func containsRun(args, want []string) bool {
	for i := range args {
		if i+len(want) <= len(args) && slices.Equal(args[i:i+len(want)], want) {
			return true
		}
	}
	return false
}

func TestSSH(t *testing.T) {
	srv := rentaltest.NewServer(t)
	log := fakeSSH(t)
	id := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning)
	if got := rentaltest.Run(context.Background(), ssh.NewSSHCmd(), id); got.Err != nil {
		t.Fatal(got.Err)
	}
	args := loggedArgs(t, log)
	knownHosts := "UserKnownHostsFile=" + filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "hyperbolic", "known_hosts")
	if len(args) == 0 || args[len(args)-1] != "ubuntu@203.0.113.10" || !slices.Contains(args, knownHosts) || slices.Contains(args, "BatchMode=yes") {
		t.Errorf("ssh args = %q", args)
	}
	if _, err := os.Stat(filepath.Dir(strings.TrimPrefix(knownHosts, "UserKnownHostsFile="))); err != nil {
		t.Errorf("known_hosts directory was not created: %v", err)
	}
}

func TestSSHNeedsARunningRental(t *testing.T) {
	srv := rentaltest.NewServer(t)
	log := fakeSSH(t)
	id := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusPending)
	got := rentaltest.Run(context.Background(), ssh.NewSSHCmd(), id)
	if got.Err == nil || !strings.Contains(got.Err.Error(), "is Pending") || loggedArgs(t, log) != nil {
		t.Fatalf("ssh to a pending rental = %v", got.Err)
	}
	running := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning)
	got = rentaltest.Run(context.Background(), ssh.NewSSHCmd(), "--node", "1", running)
	if got.Err == nil || !strings.Contains(got.Err.Error(), "--node must be 0 to 0") {
		t.Fatalf("ssh --node 1 = %v", got.Err)
	}
}

func TestSSHRejectsInvalidEndpointBeforeLaunching(t *testing.T) {
	rentaltest.NewServer(t)
	log := fakeSSH(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"state":"active","rental":{"rentalId":"rnt_1","status":"Running","sshEndpoints":[{"user":"-invalid","host":"203.0.113.10","port":22}]}}`)
	}))
	defer srv.Close()
	got := rentaltest.Run(t.Context(), ssh.NewSSHCmd(), "--api-url", srv.URL, "rnt_1")
	if got.Err == nil || !strings.Contains(got.Err.Error(), "invalid SSH endpoint") || loggedArgs(t, log) != nil {
		t.Fatalf("ssh with an invalid endpoint = %v; expected rejection before launching ssh", got.Err)
	}
}

func TestSSHRejectedKeyIsExplained(t *testing.T) {
	rentaltest.NewServer(t)
	log := fakeSSH(t)
	t.Setenv(config.EnvAPIKey, "sk_wrong")
	got := rentaltest.Run(t.Context(), ssh.NewSSHCmd(), "rnt_x")
	if !hyperbolic.IsUnauthorized(got.Err) || !strings.Contains(got.Err.Error(), "run `hb account key`") || loggedArgs(t, log) != nil {
		t.Fatalf("ssh with a rejected key = %v; expected the API key hint without launching ssh", got.Err)
	}
}

func TestSSHNeedsTheProgram(t *testing.T) {
	srv := rentaltest.NewServer(t)
	t.Setenv("PATH", t.TempDir())
	got := rentaltest.Run(context.Background(), ssh.NewSSHCmd(), rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning))
	if got.Err == nil || !strings.Contains(got.Err.Error(), "hb needs ssh on your PATH") {
		t.Fatalf("ssh without ssh = %v", got.Err)
	}
}

func TestExec(t *testing.T) {
	srv := rentaltest.NewServer(t)
	log := fakeSSH(t)
	id := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning)
	key := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(key, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"-i", key, id, "echo", "a b", "-n"},
		{"-i", key, id, "--", "echo", "a b", "-n"},
	} {
		if got := rentaltest.Run(context.Background(), exec.NewExecCmd(), args...); got.Err != nil {
			t.Fatalf("exec %q = %v", args, got.Err)
		}
		logged := loggedArgs(t, log)
		if !containsRun(logged, []string{"ubuntu@203.0.113.10", "--", "echo 'a b' -n"}) ||
			!containsRun(logged, []string{"-i", key}) || !slices.Contains(logged, "BatchMode=yes") {
			t.Errorf("exec %q ran ssh %q", args, logged)
		}
	}
}

func TestExecExitsWithTheRemoteStatus(t *testing.T) {
	srv := rentaltest.NewServer(t)
	fakeSSH(t)
	t.Setenv("FAKE_SSH_EXIT", "3")
	got := rentaltest.Run(context.Background(), exec.NewExecCmd(), rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning), "false")
	var exit *sshcmd.ExitError
	if !errors.As(got.Err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("exec = %v, want exit status 3", got.Err)
	}
}

func TestForward(t *testing.T) {
	srv := rentaltest.NewServer(t)
	log := fakeSSH(t)
	id := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning)
	got := rentaltest.Run(context.Background(), forward.NewForwardCmd(), id, "9000:8888")
	if got.Err != nil {
		t.Fatal(got.Err)
	}
	if strings.TrimSpace(got.Stdout) != "http://localhost:9000" {
		t.Errorf("stdout = %q", got.Stdout)
	}
	if want := "Forwarding localhost:9000 to port 8888 on rental " + id + ". Press Ctrl+C to stop."; !strings.Contains(got.Stderr, want) {
		t.Errorf("stderr = %q; want %q", got.Stderr, want)
	}
	if logged := loggedArgs(t, log); !containsRun(logged, []string{"-N", "-o", "ExitOnForwardFailure=yes", "-L", "127.0.0.1:9000:localhost:8888"}) {
		t.Errorf("forward ran ssh %q", logged)
	}

	for _, ports := range []string{"0", "http", "8000:99999"} {
		got := rentaltest.Run(context.Background(), forward.NewForwardCmd(), id, ports)
		if got.Err == nil || !strings.Contains(got.Err.Error(), "is not a port number") {
			t.Errorf("forward %s = %v", ports, got.Err)
		}
	}
}

func TestCp(t *testing.T) {
	srv := rentaltest.NewServer(t)
	log := fakeSSH(t)
	id := rentaltest.SeedRental(t, srv, hyperbolic.RentalStatusRunning)

	if got := rentaltest.Run(context.Background(), cp.NewCpCmd(), "train.py", id+":jobs/"); got.Err != nil {
		t.Fatal(got.Err)
	}
	if logged := loggedArgs(t, log); !containsRun(logged, []string{"-P", "22", "--", "train.py", "ubuntu@203.0.113.10:jobs/"}) {
		t.Errorf("upload ran scp %q", logged)
	}

	if got := rentaltest.Run(context.Background(), cp.NewCpCmd(), "-r", id+":checkpoints", "./out"); got.Err != nil {
		t.Fatal(got.Err)
	}
	if logged := loggedArgs(t, log); !containsRun(logged, []string{"-r", "--", "ubuntu@203.0.113.10:checkpoints", "./out"}) {
		t.Errorf("download ran scp %q", logged)
	}

	for _, args := range [][]string{{"a", "b"}, {id + ":a", id + ":b"}, {"./x:y", "z"}} {
		got := rentaltest.Run(context.Background(), cp.NewCpCmd(), args...)
		if got.Err == nil || !strings.Contains(got.Err.Error(), "one of <src> and <dst>") {
			t.Errorf("cp %q = %v", args, got.Err)
		}
	}
}

func TestSSHCommandsDoNotRegisterOutputFlags(t *testing.T) {
	for _, cmd := range []*naja.Command{ssh.NewSSHCmd(), cp.NewCpCmd(), exec.NewExecCmd(), forward.NewForwardCmd()} {
		for _, flag := range []string{"json", "output"} {
			if cmd.Flags().Lookup(flag) != nil {
				t.Errorf("%s registered --%s", cmd.Name(), flag)
			}
		}
	}
}

// fakeSSH puts ssh and scp scripts first on PATH. Each records its arguments,
// one per line, and exits with the status in FAKE_SSH_EXIT.
func fakeSSH(t *testing.T) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "args")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > \"$FAKE_SSH_LOG\"\nexit ${FAKE_SSH_EXIT:-0}\n"
	for _, name := range []string{"ssh", "scp"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("FAKE_SSH_LOG", log)
	t.Setenv("FAKE_SSH_EXIT", "0")
	return log
}

// loggedArgs returns what the fake ssh or scp was called with, or nil if it never ran.
func loggedArgs(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

package rentals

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
	srv := newServer(t)
	log := fakeSSH(t)
	id := rent(t, srv, hyperbolic.RentalStatusRunning)
	if got := run(context.Background(), newSSHCmd(&sshCommander{}), id); got.err != nil {
		t.Fatal(got.err)
	}
	args := loggedArgs(t, log)
	knownHosts := "UserKnownHostsFile=" + filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "hyperbolic", "known_hosts")
	if args[len(args)-1] != "ubuntu@203.0.113.10" || !slices.Contains(args, knownHosts) || slices.Contains(args, "BatchMode=yes") {
		t.Errorf("ssh args = %q", args)
	}
	if _, err := os.Stat(filepath.Dir(strings.TrimPrefix(knownHosts, "UserKnownHostsFile="))); err != nil {
		t.Errorf("known_hosts directory was not created: %v", err)
	}
}

func TestSSHNeedsARunningRental(t *testing.T) {
	srv := newServer(t)
	log := fakeSSH(t)
	id := rent(t, srv, hyperbolic.RentalStatusPending)
	got := run(context.Background(), newSSHCmd(&sshCommander{}), id)
	if got.err == nil || !strings.Contains(got.err.Error(), "is Pending") || loggedArgs(t, log) != nil {
		t.Fatalf("ssh to a pending rental = %v", got.err)
	}
	running := rent(t, srv, hyperbolic.RentalStatusRunning)
	got = run(context.Background(), newSSHCmd(&sshCommander{}), "--node", "1", running)
	if got.err == nil || !strings.Contains(got.err.Error(), "--node must be 0 to 0") {
		t.Fatalf("ssh --node 1 = %v", got.err)
	}
}

func TestSSHRejectsInvalidEndpointBeforeLaunching(t *testing.T) {
	newServer(t)
	log := fakeSSH(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"state":"active","rental":{"rentalId":"rnt_1","status":"Running","sshEndpoints":[{"user":"-invalid","host":"203.0.113.10","port":22}]}}`)
	}))
	defer srv.Close()
	got := run(t.Context(), newSSHCmd(&sshCommander{}), "--api-url", srv.URL, "rnt_1")
	if got.err == nil || !strings.Contains(got.err.Error(), "invalid SSH endpoint") || loggedArgs(t, log) != nil {
		t.Fatalf("ssh with an invalid endpoint = %v; expected rejection before launching ssh", got.err)
	}
}

func TestSSHNeedsTheProgram(t *testing.T) {
	srv := newServer(t)
	t.Setenv("PATH", t.TempDir())
	got := run(context.Background(), newSSHCmd(&sshCommander{}), rent(t, srv, hyperbolic.RentalStatusRunning))
	if got.err == nil || !strings.Contains(got.err.Error(), "hb needs ssh on your PATH") {
		t.Fatalf("ssh without ssh = %v", got.err)
	}
}

func TestExec(t *testing.T) {
	srv := newServer(t)
	log := fakeSSH(t)
	id := rent(t, srv, hyperbolic.RentalStatusRunning)
	key := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(key, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"-i", key, id, "echo", "a b", "-n"},
		{"-i", key, id, "--", "echo", "a b", "-n"},
	} {
		if got := run(context.Background(), newExecCmd(&execCommander{}), args...); got.err != nil {
			t.Fatalf("exec %q = %v", args, got.err)
		}
		logged := loggedArgs(t, log)
		if !containsRun(logged, []string{"ubuntu@203.0.113.10", "--", "echo 'a b' -n"}) ||
			!containsRun(logged, []string{"-i", key}) || !slices.Contains(logged, "BatchMode=yes") {
			t.Errorf("exec %q ran ssh %q", args, logged)
		}
	}
}

func TestExecExitsWithTheRemoteStatus(t *testing.T) {
	srv := newServer(t)
	fakeSSH(t)
	t.Setenv("FAKE_SSH_EXIT", "3")
	got := run(context.Background(), newExecCmd(&execCommander{}), rent(t, srv, hyperbolic.RentalStatusRunning), "false")
	var exit *sshcmd.ExitError
	if !errors.As(got.err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("exec = %v, want exit status 3", got.err)
	}
}

func TestForward(t *testing.T) {
	srv := newServer(t)
	log := fakeSSH(t)
	id := rent(t, srv, hyperbolic.RentalStatusRunning)
	got := run(context.Background(), newForwardCmd(&forwardCommander{}), id, "9000:8888")
	if got.err != nil {
		t.Fatal(got.err)
	}
	if strings.TrimSpace(got.stdout) != "http://localhost:9000" {
		t.Errorf("stdout = %q", got.stdout)
	}
	if logged := loggedArgs(t, log); !containsRun(logged, []string{"-L", "127.0.0.1:9000:localhost:8888"}) || !slices.Contains(logged, "-N") {
		t.Errorf("forward ran ssh %q", logged)
	}

	for _, ports := range []string{"0", "http", "8000:99999"} {
		got := run(context.Background(), newForwardCmd(&forwardCommander{}), id, ports)
		if got.err == nil || !strings.Contains(got.err.Error(), "is not a port number") {
			t.Errorf("forward %s = %v", ports, got.err)
		}
	}
}

func TestCp(t *testing.T) {
	srv := newServer(t)
	log := fakeSSH(t)
	id := rent(t, srv, hyperbolic.RentalStatusRunning)

	if got := run(context.Background(), newCpCmd(&cpCommander{}), "train.py", id+":jobs/"); got.err != nil {
		t.Fatal(got.err)
	}
	if logged := loggedArgs(t, log); !containsRun(logged, []string{"-P", "22", "--", "train.py", "ubuntu@203.0.113.10:jobs/"}) {
		t.Errorf("upload ran scp %q", logged)
	}

	if got := run(context.Background(), newCpCmd(&cpCommander{}), "-r", id+":checkpoints", "./out"); got.err != nil {
		t.Fatal(got.err)
	}
	if logged := loggedArgs(t, log); !containsRun(logged, []string{"-r", "--", "ubuntu@203.0.113.10:checkpoints", "./out"}) {
		t.Errorf("download ran scp %q", logged)
	}

	for _, args := range [][]string{{"a", "b"}, {id + ":a", id + ":b"}, {"./x:y", "z"}} {
		got := run(context.Background(), newCpCmd(&cpCommander{}), args...)
		if got.err == nil || !strings.Contains(got.err.Error(), "one of <src> and <dst>") {
			t.Errorf("cp %q = %v", args, got.err)
		}
	}
}

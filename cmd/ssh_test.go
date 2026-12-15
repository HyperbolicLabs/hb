package cmd_test

import (
	"bytes"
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
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd/cp"
	"github.com/HyperbolicLabs/hb/cmd/exec"
	"github.com/HyperbolicLabs/hb/cmd/forward"
	"github.com/HyperbolicLabs/hb/cmd/ssh"
	"github.com/HyperbolicLabs/hb/internal/config"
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
	srv := newSSHServer(t)
	log := fakeSSH(t)
	id := sshRental(t, srv, hyperbolic.RentalStatusRunning)
	if got := runSSHCommand(context.Background(), ssh.NewSSHCmd(), id); got.err != nil {
		t.Fatal(got.err)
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
	srv := newSSHServer(t)
	log := fakeSSH(t)
	id := sshRental(t, srv, hyperbolic.RentalStatusPending)
	got := runSSHCommand(context.Background(), ssh.NewSSHCmd(), id)
	if got.err == nil || !strings.Contains(got.err.Error(), "is Pending") || loggedArgs(t, log) != nil {
		t.Fatalf("ssh to a pending rental = %v", got.err)
	}
	running := sshRental(t, srv, hyperbolic.RentalStatusRunning)
	got = runSSHCommand(context.Background(), ssh.NewSSHCmd(), "--node", "1", running)
	if got.err == nil || !strings.Contains(got.err.Error(), "--node must be 0 to 0") {
		t.Fatalf("ssh --node 1 = %v", got.err)
	}
}

func TestSSHRejectsInvalidEndpointBeforeLaunching(t *testing.T) {
	newSSHServer(t)
	log := fakeSSH(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"state":"active","rental":{"rentalId":"rnt_1","status":"Running","sshEndpoints":[{"user":"-invalid","host":"203.0.113.10","port":22}]}}`)
	}))
	defer srv.Close()
	got := runSSHCommand(t.Context(), ssh.NewSSHCmd(), "--api-url", srv.URL, "rnt_1")
	if got.err == nil || !strings.Contains(got.err.Error(), "invalid SSH endpoint") || loggedArgs(t, log) != nil {
		t.Fatalf("ssh with an invalid endpoint = %v; expected rejection before launching ssh", got.err)
	}
}

func TestSSHRejectedKeyIsExplained(t *testing.T) {
	newSSHServer(t)
	log := fakeSSH(t)
	t.Setenv(config.EnvAPIKey, "sk_wrong")
	got := runSSHCommand(t.Context(), ssh.NewSSHCmd(), "rnt_x")
	if !hyperbolic.IsUnauthorized(got.err) || !strings.Contains(got.err.Error(), "run `hb account key`") || loggedArgs(t, log) != nil {
		t.Fatalf("ssh with a rejected key = %v; expected the API key hint without launching ssh", got.err)
	}
}

func TestSSHNeedsTheProgram(t *testing.T) {
	srv := newSSHServer(t)
	t.Setenv("PATH", t.TempDir())
	got := runSSHCommand(context.Background(), ssh.NewSSHCmd(), sshRental(t, srv, hyperbolic.RentalStatusRunning))
	if got.err == nil || !strings.Contains(got.err.Error(), "hb needs ssh on your PATH") {
		t.Fatalf("ssh without ssh = %v", got.err)
	}
}

func TestExec(t *testing.T) {
	srv := newSSHServer(t)
	log := fakeSSH(t)
	id := sshRental(t, srv, hyperbolic.RentalStatusRunning)
	key := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(key, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"-i", key, id, "echo", "a b", "-n"},
		{"-i", key, id, "--", "echo", "a b", "-n"},
	} {
		if got := runSSHCommand(context.Background(), exec.NewExecCmd(), args...); got.err != nil {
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
	srv := newSSHServer(t)
	fakeSSH(t)
	t.Setenv("FAKE_SSH_EXIT", "3")
	got := runSSHCommand(context.Background(), exec.NewExecCmd(), sshRental(t, srv, hyperbolic.RentalStatusRunning), "false")
	var exit *sshcmd.ExitError
	if !errors.As(got.err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("exec = %v, want exit status 3", got.err)
	}
}

func TestForward(t *testing.T) {
	srv := newSSHServer(t)
	log := fakeSSH(t)
	id := sshRental(t, srv, hyperbolic.RentalStatusRunning)
	got := runSSHCommand(context.Background(), forward.NewForwardCmd(), id, "9000:8888")
	if got.err != nil {
		t.Fatal(got.err)
	}
	if strings.TrimSpace(got.stdout) != "http://localhost:9000" {
		t.Errorf("stdout = %q", got.stdout)
	}
	if want := "Forwarding localhost:9000 to port 8888 on rental " + id + ". Press Ctrl+C to stop."; !strings.Contains(got.stderr, want) {
		t.Errorf("stderr = %q; want %q", got.stderr, want)
	}
	if logged := loggedArgs(t, log); !containsRun(logged, []string{"-N", "-o", "ExitOnForwardFailure=yes", "-L", "127.0.0.1:9000:localhost:8888"}) {
		t.Errorf("forward ran ssh %q", logged)
	}

	for _, ports := range []string{"0", "http", "8000:99999"} {
		got := runSSHCommand(context.Background(), forward.NewForwardCmd(), id, ports)
		if got.err == nil || !strings.Contains(got.err.Error(), "is not a port number") {
			t.Errorf("forward %s = %v", ports, got.err)
		}
	}
}

func TestCp(t *testing.T) {
	srv := newSSHServer(t)
	log := fakeSSH(t)
	id := sshRental(t, srv, hyperbolic.RentalStatusRunning)

	if got := runSSHCommand(context.Background(), cp.NewCpCmd(), "train.py", id+":jobs/"); got.err != nil {
		t.Fatal(got.err)
	}
	if logged := loggedArgs(t, log); !containsRun(logged, []string{"-P", "22", "--", "train.py", "ubuntu@203.0.113.10:jobs/"}) {
		t.Errorf("upload ran scp %q", logged)
	}

	if got := runSSHCommand(context.Background(), cp.NewCpCmd(), "-r", id+":checkpoints", "./out"); got.err != nil {
		t.Fatal(got.err)
	}
	if logged := loggedArgs(t, log); !containsRun(logged, []string{"-r", "--", "ubuntu@203.0.113.10:checkpoints", "./out"}) {
		t.Errorf("download ran scp %q", logged)
	}

	for _, args := range [][]string{{"a", "b"}, {id + ":a", id + ":b"}, {"./x:y", "z"}} {
		got := runSSHCommand(context.Background(), cp.NewCpCmd(), args...)
		if got.err == nil || !strings.Contains(got.err.Error(), "one of <src> and <dst>") {
			t.Errorf("cp %q = %v", args, got.err)
		}
	}
}

// The SSH commands validate configuration before reading input, launching a
// subprocess or sending a request.
func TestSSHPreparationRejectsBadConfigWithoutRequests(t *testing.T) {
	commands := []struct {
		name string
		new  func() *naja.Command
		args []string
	}{
		{"ssh", ssh.NewSSHCmd, []string{"rnt_x"}},
		{"exec", exec.NewExecCmd, []string{"rnt_x", "true"}},
		{"forward", forward.NewForwardCmd, []string{"rnt_x", "8000"}},
		{"cp", cp.NewCpCmd, []string{"a", "rnt_x:b"}},
	}
	for _, tc := range commands {
		t.Run(tc.name+" unsafe URL", func(t *testing.T) {
			srv := newSSHServer(t)
			log := fakeSSH(t)
			// Flags go before positional args so exec's command is not parsed.
			args := append([]string{"--api-url", "http://remote.example.com"}, tc.args...)
			cmd := tc.new()
			cmd.SetIn(forbiddenInput{t})
			got := runSSHCommand(context.Background(), cmd, args...)
			if got.err == nil || !strings.Contains(got.err.Error(), "refusing plaintext") {
				t.Fatalf("error = %v, want the unsafe URL refused", got.err)
			}
			if n := srv.Requests(http.MethodGet, "/v2/on-demand/rental"); n != 0 || got.stdout != "" || loggedArgs(t, log) != nil {
				t.Fatalf("ran before refusing: requests=%d stdout=%q", n, got.stdout)
			}
		})
		t.Run(tc.name+" no key", func(t *testing.T) {
			srv := newSSHServer(t)
			fakeSSH(t)
			t.Setenv(config.EnvAPIKey, "")
			got := runSSHCommand(context.Background(), tc.new(), tc.args...)
			if got.err == nil || !strings.Contains(got.err.Error(), "rentals need an API key: run `hb account key set`") {
				t.Fatalf("error = %v, want the API key setup hint", got.err)
			}
			if n := srv.Requests(http.MethodGet, "/v2/on-demand/rental"); n != 0 {
				t.Fatalf("sent %d requests without a key", n)
			}
		})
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

// newSSHServer starts the SDK's fake API and points hb at it with its key,
// keeping the developer's own key and config out of the test.
func newSSHServer(t *testing.T) *hyperbolictest.Server {
	t.Helper()
	srv := hyperbolictest.NewServer(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIURL, srv.URL)
	t.Setenv(config.EnvAPIKey, srv.APIKey)
	return srv
}

// sshRental creates a one-GPU rental on the fake and returns its ID.
func sshRental(t *testing.T, srv *hyperbolictest.Server, status hyperbolic.RentalStatus) string {
	t.Helper()
	r, err := srv.Client(t).Rentals.Create(context.Background(), hyperbolic.CreateRentalParams{
		RentalType: hyperbolic.RentalTypeVirtualMachine,
		GPUType:    hyperbolic.Ptr("h100"),
		GPUCount:   1,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv.SetRentalStatus(r.RentalID, status)
	return r.RentalID
}

type sshResult struct {
	stdout, stderr string
	err            error
}

type forbiddenInput struct{ t *testing.T }

func (r forbiddenInput) Read([]byte) (int, error) {
	r.t.Fatal("read stdin before validating the API URL")
	return 0, nil
}

func runSSHCommand(ctx context.Context, cmd *naja.Command, args ...string) sshResult {
	var stdout, stderr bytes.Buffer
	cmd.SetArgs(args)
	if cmd.InOrStdin() == os.Stdin {
		cmd.SetIn(strings.NewReader(""))
	}
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	err := cmd.ExecuteContext(ctx)
	return sshResult{stdout.String(), stderr.String(), err}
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

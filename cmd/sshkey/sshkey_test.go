package sshkey_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd"
)

type commandResult struct {
	out  string
	diag string
	err  error
}

type unreadInput struct{ read bool }

func (r *unreadInput) Read([]byte) (int, error) {
	r.read = true
	return 0, errors.New("command read noninteractive stdin")
}

func run(t *testing.T, args ...string) commandResult {
	t.Helper()
	return runSSHKey(t, cmd.NewRootCmd(), args...)
}

func runSSHKey(t *testing.T, root *naja.Command, args ...string) commandResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	in := &unreadInput{}
	root.SetArgs(append([]string{"ssh-key"}, args...))
	root.SetIn(in)
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	err := root.Execute()
	if in.read {
		t.Error("command read noninteractive stdin")
	}
	return commandResult{out: stdout.String(), diag: stderr.String(), err: err}
}

func setConfig(t *testing.T, key string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HYPERBOLIC_API_KEY", key)
	t.Setenv("HYPERBOLIC_API_URL", "")
}

func requireSuccess(t *testing.T, result commandResult) {
	t.Helper()
	if result.err != nil || result.diag != "" {
		t.Fatalf("command failed: %v; stderr: %q", result.err, result.diag)
	}
}

func requireFailure(t *testing.T, result commandResult, want string) {
	t.Helper()
	if result.err == nil || !strings.Contains(result.err.Error(), want) || result.out != "" {
		t.Fatalf("command = %+v, want error containing %q and empty stdout", result, want)
	}
}

func decode[T any](t *testing.T, result commandResult) T {
	t.Helper()
	requireSuccess(t, result)
	var data T
	if err := json.Unmarshal([]byte(result.out), &data); err != nil {
		t.Fatalf("decode JSON %q: %v", result.out, err)
	}
	return data
}

func writeKeyFile(t *testing.T, material string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.pub")
	if err := os.WriteFile(path, []byte(material), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func unexpectedRequestServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	return srv, &requests
}

func TestBareSSHKeyShowsHelp(t *testing.T) {
	setConfig(t, "")
	result := run(t)
	requireSuccess(t, result)
	for _, text := range []string{"hb ssh-key", "hb ssh-key ls --json", "add", "rename", "remove", "attach", "detach"} {
		if !strings.Contains(result.out, text) {
			t.Errorf("help %q does not contain %q", result.out, text)
		}
	}
}

func TestSSHKeyRejectsUnsafeURLBeforeInputOrRequest(t *testing.T) {
	setConfig(t, hyperbolictest.DefaultAPIKey)
	srv, requests := unexpectedRequestServer(t)
	t.Setenv("HYPERBOLIC_API_URL", srv.URL)
	for _, args := range [][]string{
		{"ls"},
		{"ls", "--machine", "rnt_test"},
		{"add", filepath.Join(t.TempDir(), "nonexistent.pub")},
		{"rename", "42", "--name", "laptop"},
		{"remove", "42"},
		{"attach", "42", "--machine", "rnt_test"},
		{"detach", "42", "--machine", "rnt_test"},
	} {
		t.Run(strings.Join(args[:min(len(args), 2)], " "), func(t *testing.T) {
			requireFailure(t, run(t, append(args, "--api-url", "http://remote.example.com", "--json")...), "refusing plaintext")
		})
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("requests = %d, want none", got)
	}
}

func TestSSHKeyValidatesFlagsBeforeRequest(t *testing.T) {
	setConfig(t, hyperbolictest.DefaultAPIKey)
	srv, _ := unexpectedRequestServer(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"ls", "--machine", " "}, "--machine requires a machine ID"},
		{[]string{"ls", "--rental", "rnt_test"}, "unknown flag: --rental"},
		{[]string{"ls", "--output", "yaml"}, "unknown output format"},
		{[]string{"add", "missing.pub", "--name", " "}, "--name"},
		{[]string{"rename", "42"}, "--name"},
		{[]string{"rename", "0", "--name", "laptop"}, "KEY_ID"},
		{[]string{"rename", "42", "--name", strings.Repeat("a", 256)}, "255"},
		{[]string{"remove", "9007199254740992", "--yes"}, "KEY_ID"},
		{[]string{"attach", "42"}, "--machine requires a machine ID"},
		{[]string{"attach", "42", "--rental", "rnt_test"}, "unknown flag: --rental"},
		{[]string{"detach", "42", "--rental", "rnt_test", "--yes"}, "unknown flag: --rental"},
		{[]string{"detach", "invalid", "--machine", "rnt_test", "--yes"}, "KEY_ID must be a positive integer from `hb ssh-key ls`"},
	} {
		t.Run(strings.Join(tc.args[:min(len(tc.args), 2)], " "), func(t *testing.T) {
			requireFailure(t, run(t, append(tc.args, "--api-url", srv.URL)...), tc.want)
		})
	}
}

func TestSSHKeyGuardedWritesRequireYesInJSONOrWithoutTerminal(t *testing.T) {
	setConfig(t, hyperbolictest.DefaultAPIKey)
	srv, _ := unexpectedRequestServer(t)
	for _, args := range [][]string{{"remove", "42"}, {"detach", "42", "--machine", "rnt_test"}} {
		t.Run(args[0], func(t *testing.T) {
			for _, flags := range [][]string{nil, {"--json"}, {"--output", "json"}} {
				invocation := append(append([]string{}, args...), "--api-url", srv.URL)
				requireFailure(t, run(t, append(invocation, flags...)...), "pass --yes")
			}
			root := cmd.NewRootCmd()
			requireFailure(t, runSSHKey(t, root, append(args, "--api-url", "http://remote.example.com", "--json", "--yes")...), "refusing plaintext")
			requireFailure(t, runSSHKey(t, root, append(args, "--api-url", srv.URL, "--json")...), "pass --yes")
		})
	}
}

func TestSSHKeyYesDoesNotCarryOverAfterInvalidInvocation(t *testing.T) {
	setConfig(t, hyperbolictest.DefaultAPIKey)
	srv, _ := unexpectedRequestServer(t)
	for _, args := range [][]string{{"remove", "42"}, {"detach", "42", "--machine", "rnt_test"}} {
		for _, tc := range []struct{ name, extra, want string }{
			{"flag parse error", "--unknown-flag", "unknown flag"},
			{"invalid args", "extra", "accepts 1 arg(s), received 2"},
		} {
			t.Run(args[0]+"/"+tc.name, func(t *testing.T) {
				root := cmd.NewRootCmd()
				validArgs := append(append([]string{}, args...), "--api-url", srv.URL, "--json")
				requireFailure(t, runSSHKey(t, root, append(validArgs, "--yes", tc.extra)...), tc.want)
				requireFailure(t, runSSHKey(t, root, validArgs...), "pass --yes")
			})
		}
	}
}

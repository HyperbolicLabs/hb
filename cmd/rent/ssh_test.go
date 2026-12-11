package rent

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
)

func TestSSHRequiresEndpointSelectionAndUsesStructuredArguments(t *testing.T) {
	srv := rentalServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v2/on-demand/rental" || r.URL.Query().Get("rentalId") != "r1" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		respond(w, `{"state":"active","rental":{"rentalId":"r1","status":"Running","sshEndpoints":[
			{"host":"-malformed","user":"ubuntu","port":22},
			{"host":"2001:db8::1","user":"ubuntu","port":2222}],"instances":[{"ssh":"not a connection command"}]}}`)
	})
	calls := 0
	connect := func(_ context.Context, in io.Reader, out, errw io.Writer, args []string) error {
		calls++
		if !slices.Equal(args, []string{"-p", "2222", "-l", "ubuntu", "--", "2001:db8::1"}) {
			t.Errorf("ssh args = %q", args)
		}
		if _, ok := in.(noRead); !ok {
			t.Errorf("stdin not forwarded: %T", in)
		}
		_, _ = fmt.Fprintln(out, "ssh stdout")
		_, _ = fmt.Fprintln(errw, "ssh stderr")
		return nil
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"r1"}, "multiple SSH endpoints"},
		{[]string{"r1", "--endpoint", "1"}, "invalid SSH host"},
		{[]string{"r1", "--endpoint", "3"}, "between 1 and 2"},
	} {
		expectError(t, run(t, t.Context(), newSSHCmd(&sshCommander{connect: connect}), srv.URL, tc.args...), tc.want)
	}
	if calls != 0 {
		t.Fatalf("launched SSH %d times with an unconfirmed or invalid endpoint", calls)
	}
	got := run(t, t.Context(), newSSHCmd(&sshCommander{connect: connect}), srv.URL, "r1", "--endpoint", "2")
	if got.err != nil || got.stdout != "ssh stdout\n" || got.stderr != "ssh stderr\n" || calls != 1 {
		t.Fatalf("ssh = %+v; calls=%d", got, calls)
	}
}

func TestSSHRejectsUntrustedTokens(t *testing.T) {
	for _, endpoint := range []hyperbolic.SSHEndpoint{
		{Host: "host.example", Port: 22, User: "user@other"},
		{Host: "host.example", Port: 22, User: "-oProxyCommand"},
		{Host: "host.example", Port: 22, User: "a'b"},
		{Host: "host.example", Port: 0, User: "user"},
		{Host: "host.example", Port: 65536, User: "user"},
		{Host: "ssh://host.example", Port: 22, User: "user"},
		{Host: "host.example extra", Port: 22, User: "user"},
		{Host: "fe80::1%zone", Port: 22, User: "user"},
	} {
		if args, err := sshArgs(endpoint); err == nil {
			t.Errorf("sshArgs(%+v) accepted: %q", endpoint, args)
		}
	}
}

func TestOpenSSHPreservesIOAndNonzeroStatus(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a Unix executable fixture")
	}
	dir := t.TempDir()
	program := "#!/bin/sh\nread -r line\nprintf 'received: %s\\n' \"$line\"\nprintf 'ssh diagnostic\\n' >&2\nexit 42\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(program), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	var out, errw bytes.Buffer
	err := openSSH(t.Context(), strings.NewReader("user input\n"), &out, &errw, []string{"--", "host.example"})
	exit, ok := err.(*exec.ExitError)
	if !ok || exit.ExitCode() != 42 || out.String() != "received: user input\n" || errw.String() != "ssh diagnostic\n" {
		t.Fatalf("ssh err=%v, stdout=%q, stderr=%q", err, out.String(), errw.String())
	}
}

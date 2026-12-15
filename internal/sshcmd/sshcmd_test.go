package sshcmd

import (
	"context"
	"errors"
	"net"
	"slices"
	"testing"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
)

var ep = hyperbolic.SSHEndpoint{Host: "203.0.113.10", Port: 2222, User: "ubuntu"}

func TestQuote(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"nvidia-smi"}, "nvidia-smi"},
		{[]string{"python", "train.py", "--epochs=3"}, "python train.py --epochs=3"},
		{[]string{"echo", "a b"}, "echo 'a b'"},
		{[]string{"echo", "it's"}, `echo 'it'\''s'`},
		{[]string{"echo", ""}, "echo ''"},
		{[]string{"sh", "-c", "ls | wc -l; echo $HOME"}, "sh -c 'ls | wc -l; echo $HOME'"},
	} {
		if got := Quote(tc.args); got != tc.want {
			t.Errorf("Quote(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestSSHArgs(t *testing.T) {
	opts := Options{KnownHosts: "/cfg/known_hosts", Identity: "/keys/id", Batch: true}
	got := SSH(ep, opts, []string{"-N"}, []string{"echo", "a b"})
	want := []string{
		"-o", "UserKnownHostsFile=/cfg/known_hosts", "-o", "StrictHostKeyChecking=accept-new", "-o", "LogLevel=ERROR",
		"-i", "/keys/id", "-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes",
		"-p", "2222", "-N", "ubuntu@203.0.113.10", "--", "echo 'a b'",
	}
	if !slices.Equal(got, want) {
		t.Errorf("SSH() =\n%q\nwant\n%q", got, want)
	}
	shell := SSH(ep, Options{KnownHosts: "/cfg/known_hosts"}, nil, nil)
	if shell[len(shell)-1] != "ubuntu@203.0.113.10" || slices.Contains(shell, "BatchMode=yes") {
		t.Errorf("interactive SSH() = %q", shell)
	}
}

func TestSCPArgs(t *testing.T) {
	got := SCP(ep, Options{KnownHosts: "/k"}, true, "model.bin", Remote(ep, "weights/"))
	want := []string{"-o", "UserKnownHostsFile=/k", "-o", "StrictHostKeyChecking=accept-new", "-o", "LogLevel=ERROR", "-P", "2222", "-r", "--", "model.bin", "ubuntu@203.0.113.10:weights/"}
	if !slices.Equal(got, want) {
		t.Errorf("SCP() =\n%q\nwant\n%q", got, want)
	}
	v6 := hyperbolic.SSHEndpoint{Host: "2001:db8::1", Port: 22, User: "root"}
	if got := Remote(v6, "x"); got != "root@[2001:db8::1]:x" {
		t.Errorf("Remote(IPv6) = %q", got)
	}
}

func TestRunPassesExitStatusThrough(t *testing.T) {
	err := Run(context.Background(), "/bin/sh", []string{"-c", "exit 3"}, nil, nil, nil)
	var exit *ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 || exit.Error() != "sh exited with status 3" {
		t.Fatalf("Run() = %v, want exit status 3", err)
	}
	if err := Run(context.Background(), "sh", []string{"-c", "exit 0"}, nil, nil, nil); err != nil {
		t.Fatalf("Run() = %v", err)
	}
}

func TestRunStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := Run(ctx, "sleep", []string{"10"}, nil, nil, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Run() = %v, want the context's error", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("Run did not interrupt the program")
	}
}

func listen(t *testing.T, greeting string) hyperbolic.SSHEndpoint {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte(greeting))
			_ = conn.Close()
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	return hyperbolic.SSHEndpoint{Host: "127.0.0.1", Port: port, User: "ubuntu"}
}

func TestReady(t *testing.T) {
	ctx := context.Background()
	if !Ready(ctx, listen(t, "SSH-2.0-OpenSSH_9.6\r\n")) {
		t.Error("an SSH server was not ready")
	}
	if !Ready(ctx, listen(t, "Welcome\r\nSSH-2.0-OpenSSH_9.6\r\n")) {
		t.Error("lines before the version line were not allowed")
	}
	if Ready(ctx, listen(t, "HTTP/1.1 400 Bad Request\r\n\r\n")) {
		t.Error("a server that is not SSH was ready")
	}
	closed := listen(t, "")
	closed.Port = 1 // nothing listens there
	if Ready(ctx, closed) {
		t.Error("a closed port was ready")
	}
}

func TestReadyStopsReadingWhenCancelled(t *testing.T) {
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	if err := l.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	endpoint := hyperbolic.SSHEndpoint{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, User: "ubuntu"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan bool, 1)
	go func() { done <- Ready(ctx, endpoint) }()
	conn, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	cancel() // Keep the connection open without sending a banner.
	select {
	case ready := <-done:
		if ready {
			t.Fatal("a silent server reported ready")
		}
	case <-time.After(time.Second):
		t.Fatal("cancelling the context did not interrupt the banner read")
	}
}

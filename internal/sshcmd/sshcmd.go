// Package sshcmd runs the system ssh and scp against a rental's SSH endpoint.
// hb uses the OpenSSH the user already has, with their keys and agent, rather
// than an SSH library.
package sshcmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
)

// Options are the settings every ssh and scp call shares.
type Options struct {
	// Identity is a private key file, passed as -i.
	Identity string
	// KnownHosts is where hb records rental host keys. Rented addresses are
	// reused across customers, so they are kept out of ~/.ssh/known_hosts.
	KnownHosts string
	// Batch fails instead of prompting, for commands an agent runs.
	Batch bool
}

func (o Options) args() []string {
	args := []string{"-o", "UserKnownHostsFile=" + o.KnownHosts, "-o", "StrictHostKeyChecking=accept-new"}
	if o.Identity != "" {
		args = append(args, "-i", o.Identity, "-o", "IdentitiesOnly=yes")
	}
	if o.Batch {
		args = append(args, "-o", "BatchMode=yes")
	}
	return args
}

// SSH returns the arguments for ssh to ep: hb's options, then extra, the
// destination and, when given, the remote command quoted for the remote shell.
func SSH(ep hyperbolic.SSHEndpoint, o Options, extra []string, command []string) []string {
	args := append(o.args(), "-p", strconv.Itoa(ep.Port))
	args = append(args, extra...)
	args = append(args, ep.User+"@"+ep.Host)
	if len(command) > 0 {
		args = append(args, "--", Quote(command))
	}
	return args
}

// SCP returns the arguments for scp to copy src to dst, where the remote side
// is already written with Remote.
func SCP(ep hyperbolic.SSHEndpoint, o Options, recursive bool, src, dst string) []string {
	args := append(o.args(), "-P", strconv.Itoa(ep.Port))
	if recursive {
		args = append(args, "-r")
	}
	return append(args, "--", src, dst)
}

// Remote names path on ep the way scp expects, bracketing an IPv6 address.
func Remote(ep hyperbolic.SSHEndpoint, path string) string {
	host := ep.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return ep.User + "@" + host + ":" + path
}

// Quote joins args into one command line for the remote shell, quoting each
// argument that needs it, because ssh sends the command as a single string.
func Quote(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		if arg != "" && strings.Trim(arg, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_@%+=:,./-") == "" {
			quoted[i] = arg
			continue
		}
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}

// ExitError is a program that ran and exited with a status other than 0.
type ExitError struct {
	Program string
	Code    int
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("%s exited with status %d", e.Program, e.Code)
}

// ExitCode is the status hb exits with, so a remote command's status reaches the caller.
func (e *ExitError) ExitCode() int { return e.Code }

// Run runs program with args on the given streams. Cancelling ctx interrupts
// the program and kills it if it has not stopped after a grace period. A
// non-zero exit is an *ExitError.
func Run(ctx context.Context, program string, args []string, in io.Reader, out, errw io.Writer) error {
	c := exec.CommandContext(ctx, program, args...)
	c.Stdin, c.Stdout, c.Stderr = in, out, errw
	c.Cancel = func() error { return c.Process.Signal(os.Interrupt) }
	c.WaitDelay = 5 * time.Second
	err := c.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code := exitErr.ExitCode()
		if code < 0 {
			code = 1 // killed by a signal
		}
		return &ExitError{Program: filepath.Base(program), Code: code}
	}
	return err
}

// Ready reports whether ep answers with an SSH banner. The API reports a
// rental Running before its SSH server is up, so this is the signal that the
// machine accepts connections.
func Ready(ctx context.Context, ep hyperbolic.SSHEndpoint) bool {
	const timeout = 5 * time.Second
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ep.Host, strconv.Itoa(ep.Port)))
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	// RFC 4253 lets a server send other lines before its version line.
	lines := bufio.NewReader(conn)
	for range 10 {
		line, err := lines.ReadString('\n')
		if strings.HasPrefix(line, "SSH-") {
			return true
		}
		if err != nil {
			return false
		}
	}
	return false
}

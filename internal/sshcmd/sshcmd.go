// Package sshcmd runs the system ssh and scp against a machine's SSH endpoint.
package sshcmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
)

var (
	sshUser = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)
	dnsName = regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)*[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.?$`)
)

// ValidateEndpoint checks API-supplied fields before passing them to OpenSSH.
// A user or host must be data, not an option or a shell fragment in an SSH config expansion.
func ValidateEndpoint(ep hyperbolic.SSHEndpoint) error {
	addr, err := netip.ParseAddr(ep.Host)
	ip := err == nil && addr.Zone() == ""
	if (!ip && (len(ep.Host) > 253 || !dnsName.MatchString(ep.Host))) || !sshUser.MatchString(ep.User) || ep.Port < 1 || ep.Port > 65535 {
		return errors.New("API returned an invalid SSH endpoint (host, user or port)")
	}
	return nil
}

// Options are the settings every ssh and scp call shares.
type Options struct {
	Identity string
	// KnownHosts is kept out of ~/.ssh because rented addresses are reused.
	KnownHosts string
	Batch      bool
}

func (o Options) args() []string {
	args := []string{"-o", "UserKnownHostsFile=" + o.KnownHosts, "-o", "StrictHostKeyChecking=accept-new", "-o", "LogLevel=ERROR"}
	if o.Identity != "" {
		args = append(args, "-i", o.Identity, "-o", "IdentitiesOnly=yes")
	}
	if o.Batch {
		args = append(args, "-o", "BatchMode=yes")
	}
	return args
}

// SSH returns the arguments for ssh to ep.
func SSH(ep hyperbolic.SSHEndpoint, o Options, extra []string, command []string) []string {
	args := append(o.args(), "-p", strconv.Itoa(ep.Port))
	args = append(args, extra...)
	args = append(args, ep.User+"@"+ep.Host)
	if len(command) > 0 {
		args = append(args, "--", Quote(command))
	}
	return args
}

// SCP returns the arguments for scp to copy src to dst.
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

// Quote joins args into one remote shell command line.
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

// ExitCode is the status hb exits with.
func (e *ExitError) ExitCode() int { return e.Code }

// Run runs program. A non-zero exit is an *ExitError.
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

// Ready reports whether ep answers with an SSH banner. A machine is Running
// before its SSH server is up.
func Ready(ctx context.Context, ep hyperbolic.SSHEndpoint) bool {
	if ValidateEndpoint(ep) != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ep.Host, strconv.Itoa(ep.Port)))
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetReadDeadline(time.Now()) })
	defer stop()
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

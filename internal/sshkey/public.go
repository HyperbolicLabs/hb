// Package sshkey handles the public keys used for SSH access to rentals.
package sshkey

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"golang.org/x/crypto/ssh"
)

// Public retains the original line for explicit imports. When renting, use
// Canonical to compare keys and avoid uploading comments from local files.
type Public struct {
	Line        string
	Canonical   string
	Fingerprint string
}

// Parse accepts exactly one OpenSSH public key without authorized_keys options.
func Parse(text string) (Public, error) {
	line := strings.TrimSpace(text)
	if typeEnd := strings.IndexAny(line, " \t"); typeEnd > 0 && !strings.ContainsAny(line, "\x00\r\n") {
		key, _, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err == nil && len(options) == 0 && key.Type() == line[:typeEnd] {
			return Public{
				Line:        line,
				Canonical:   strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))),
				Fingerprint: ssh.FingerprintSHA256(key),
			}, nil
		}
	}
	return Public{}, errors.New("expected one OpenSSH public key; pass the .pub file, not a private key")
}

// Read reads a single regular file, bounded by the API's size limit.
func Read(path string) (Public, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Public{}, fmt.Errorf("stat SSH public key file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Public{}, errors.New("expected a regular public key file")
	}
	file, err := os.Open(path)
	if err != nil {
		return Public{}, fmt.Errorf("open SSH public key file: %w", err)
	}
	defer func() { _ = file.Close() }()

	const maxLength = 16384 // excluding the line ending
	data, err := io.ReadAll(io.LimitReader(file, maxLength+3))
	if err != nil {
		return Public{}, fmt.Errorf("read SSH public key file: %w", err)
	}
	if len(data) > maxLength+2 || len(strings.TrimSpace(string(data))) > maxLength {
		return Public{}, errors.New("SSH public key file is too large")
	}
	return Parse(string(data))
}

// CreateError preserves SDK status and outcome checks without printing server
// diagnostics that can echo the submitted key material.
func CreateError(err error) error { return createError{err} }

type createError struct{ error }

func (e createError) Error() string {
	if hyperbolic.HasCode(e.error, hyperbolic.CodeSSHPublicKeyAlreadyExists) {
		return "this public key already exists; run `hb ssh-key list` to find it"
	}
	if status := hyperbolic.StatusCode(e.error); status != 0 {
		return fmt.Sprintf("request failed (HTTP %d)", status)
	}
	return "could not get a valid response from the API"
}

func (e createError) Unwrap() error { return e.error }

package sshkey

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"
	"golang.org/x/crypto/ssh"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const addShortDesc = "Save an SSH public key from a file"
const addLongDesc = `Save one OpenSSH public key (usually a .pub file) to your account. Private keys are not accepted.`

type addCommander struct {
	api  command.API
	path string
	name string
}

func newAddCmd(c *addCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "add PUBLIC_KEY_FILE",
		Short: addShortDesc,
		Long:  addLongDesc,
		Args:  naja.ExactArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error {
			return c.prepare(cmd, args[0])
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return c.run(cmd)
		},
	}
	c.api.AddFlags(cmd)
	cmd.Flags().NewVar(&c.name, "name", "", "name to save with the key")
	return cmd
}

func (c *addCommander) prepare(cmd *naja.Command, path string) error {
	c.path = path
	if cmd.Flags().Changed("name") {
		if err := validateName(c.name); err != nil {
			return err
		}
	}
	return c.api.Prepare(cmd)
}

func (c *addCommander) run(cmd *naja.Command) error {
	publicKey, fingerprint, err := readPublicKeyFile(c.path)
	if err != nil {
		return err
	}
	params := hyperbolic.CreateSSHKeyParams{PublicKey: publicKey}
	if cmd.Flags().Changed("name") {
		params.Name = &c.name
	}
	key, err := c.api.Client.SSHKeys.Create(cmd.Context(), params)
	if err != nil {
		reconcile := fmt.Sprintf("run `hb ssh-key list` with the same API settings and look for fingerprint %s", fingerprint)
		return command.MutationError("add SSH key", sshKeyCreateError{err}, reconcile)
	}
	if c.api.JSON() {
		return command.WriteJSON(cmd, key)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Added SSH key %d (%s).\n", key.ID, fingerprint)
	return err
}

func readPublicKeyFile(path string) (publicKey, fingerprint string, err error) {
	file, err := os.Open(path)
	if err != nil {
		return "", "", fmt.Errorf("open SSH public key file: %w", err)
	}
	defer func() { _ = file.Close() }()

	const maxPublicKeyLength = 16384 // API limit, excluding the file's line ending
	data, err := io.ReadAll(io.LimitReader(file, maxPublicKeyLength+3))
	if err != nil {
		return "", "", fmt.Errorf("read SSH public key file: %w", err)
	}
	if len(data) > maxPublicKeyLength+2 {
		return "", "", errors.New("SSH public key file is too large")
	}
	line := strings.TrimSpace(string(data))
	if len(line) > maxPublicKeyLength {
		return "", "", errors.New("SSH public key is too long")
	}
	if typeEnd := strings.IndexAny(line, " \t"); typeEnd > 0 && !strings.ContainsAny(line, "\x00\r\n") {
		key, _, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err == nil && len(options) == 0 && key.Type() == line[:typeEnd] {
			return line, ssh.FingerprintSHA256(key), nil
		}
	}
	return "", "", errors.New("expected one OpenSSH public key in the file (use a .pub file, not a private key)")
}

// The create endpoint can echo submitted key material in its diagnostics.
// Keep the SDK error chain for status and outcome checks, but never print its text.
type sshKeyCreateError struct{ error }

func (e sshKeyCreateError) Error() string {
	if hyperbolic.HasCode(e.error, hyperbolic.CodeSSHPublicKeyAlreadyExists) {
		return "this public key already exists; run `hb ssh-key list` to find it"
	}
	if status := hyperbolic.StatusCode(e.error); status != 0 {
		return fmt.Sprintf("request failed (HTTP %d)", status)
	}
	return "could not get a valid response from the API"
}

func (e sshKeyCreateError) Unwrap() error { return e.error }

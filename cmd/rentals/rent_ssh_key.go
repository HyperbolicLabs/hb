package rentals

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"golang.org/x/crypto/ssh"
)

type rentSSHKey struct {
	id          int
	detail      string
	fingerprint string
}

// chooseSSHKey only reads the account; a key with no ID must be saved after confirmation.
func (c *rentCommander) chooseSSHKey(ctx context.Context) (rentSSHKey, error) {
	var keys []hyperbolic.SSHKeyWithLiveRentalCount
	err := c.session.call(ctx, "Checking SSH keys", func(ctx context.Context) (err error) {
		keys, err = c.session.client.SSHKeys.List(ctx)
		return err
	})
	if err != nil {
		return rentSSHKey{}, fmt.Errorf("list saved SSH keys: %w", err)
	}

	if c.sshKeyID == 0 && c.publicKey == "" {
		switch len(keys) {
		case 0:
			return rentSSHKey{}, errors.New("no SSH public key is saved; pass `--ssh-key FILE.pub` to save and authorize one")
		case 1:
			return savedRentSSHKey(keys[0])
		default:
			return rentSSHKey{}, errors.New("multiple SSH keys are saved; run `hb ssh-key list` and select one with --ssh-key-id, or pass --ssh-key FILE.pub")
		}
	}

	var match *hyperbolic.SSHKeyWithLiveRentalCount
	for i := range keys {
		k := &keys[i]
		if c.sshKeyID != 0 {
			if k.ID != c.sshKeyID {
				continue
			}
		} else if parsed := parseRentPublicKey(k.PublicKey); parsed == nil || marshalRentPublicKey(parsed) != c.publicKey {
			continue
		}
		if match != nil {
			return rentSSHKey{}, errors.New("more than one saved SSH key matches; run `hb ssh-key list` and select a unique key with --ssh-key-id")
		}
		match = k
	}
	if match != nil {
		return savedRentSSHKey(*match)
	}
	if c.sshKeyID != 0 {
		return rentSSHKey{}, fmt.Errorf("SSH key ID %d is not saved on this account; run `hb ssh-key list`", c.sshKeyID)
	}

	fingerprint := rentKeyFingerprint(c.publicKey)
	return rentSSHKey{
		detail:      fmt.Sprintf("Save public key %q (%s) to your account and authorize it on this machine.", filepath.Base(c.sshKey), fingerprint),
		fingerprint: fingerprint,
	}, nil
}

func savedRentSSHKey(k hyperbolic.SSHKeyWithLiveRentalCount) (rentSSHKey, error) {
	if k.ID <= 0 {
		return rentSSHKey{}, errors.New("the API returned a saved SSH key without a valid ID; check `hb ssh-key list`")
	}
	detail := fmt.Sprintf("Authorize saved SSH key ID %d", k.ID)
	if name := k.Name.GetOrEmpty(); name != "" {
		detail += fmt.Sprintf(" (%q)", name)
	}
	if fingerprint := rentKeyFingerprint(k.PublicKey); fingerprint != "" {
		detail += " " + fingerprint
	}
	return rentSSHKey{id: k.ID, detail: detail + " on this machine."}, nil
}

func (c *rentCommander) authorizeSSHKey(ctx context.Context, key rentSSHKey) (int, error) {
	if key.id != 0 {
		return key.id, nil
	}
	saved, err := c.session.client.SSHKeys.Create(ctx, hyperbolic.CreateSSHKeyParams{
		Name: hyperbolic.Ptr("added by hb"), PublicKey: c.publicKey,
	})
	if err != nil {
		err = rentSSHKeySaveError{err}
	} else if saved == nil || saved.ID <= 0 {
		err = fmt.Errorf("API acknowledged the SSH key without a valid ID: %w", hyperbolic.ErrOutcomeUnknown)
	}
	if hyperbolic.IsOutcomeUnknown(err) {
		return 0, fmt.Errorf("could not tell whether the SSH key was saved; no rental was requested. Run `hb ssh-key list` with the same API settings and look for %s before trying again: %w", key.fingerprint, err)
	}
	if err != nil {
		return 0, fmt.Errorf("could not save the SSH key; no rental was requested: %w", err)
	}
	return saved.ID, nil
}

// The server can echo submitted key material. Preserve status and outcome checks, not its text.
type rentSSHKeySaveError struct{ error }

func (e rentSSHKeySaveError) Error() string {
	if hyperbolic.HasCode(e.error, hyperbolic.CodeSSHPublicKeyAlreadyExists) {
		return "this key already exists; use `hb ssh-key list` to find its ID"
	}
	if status := hyperbolic.StatusCode(e.error); status != 0 {
		return fmt.Sprintf("request failed (HTTP %d)", status)
	}
	return "could not get a valid response from the API"
}

func (e rentSSHKeySaveError) Unwrap() error { return e.error }

func readRentPublicKey(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("--ssh-key: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("--ssh-key: expected a regular public key file")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("--ssh-key: %w", err)
	}
	defer func() { _ = file.Close() }()

	const maxPublicKeyLength = 16384 // API limit, excluding the file's line ending
	data, err := io.ReadAll(io.LimitReader(file, maxPublicKeyLength+3))
	if err != nil {
		return "", fmt.Errorf("--ssh-key: %w", err)
	}
	if len(data) > maxPublicKeyLength+2 || len(strings.TrimSpace(string(data))) > maxPublicKeyLength {
		return "", errors.New("--ssh-key: public key file is too large")
	}
	key := parseRentPublicKey(string(data))
	if key == nil {
		return "", errors.New("--ssh-key: expected one OpenSSH public key; pass the .pub file, not a private key")
	}
	// Do not upload a comment from a local file; it is not part of the key.
	return marshalRentPublicKey(key), nil
}

func parseRentPublicKey(text string) ssh.PublicKey {
	line := strings.TrimSpace(text)
	typeEnd := strings.IndexAny(line, " \t")
	if typeEnd <= 0 || strings.ContainsAny(line, "\x00\r\n") {
		return nil
	}
	key, _, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(options) != 0 || key.Type() != line[:typeEnd] {
		return nil
	}
	return key
}

func marshalRentPublicKey(key ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

func rentKeyFingerprint(text string) string {
	if key := parseRentPublicKey(text); key != nil {
		return ssh.FingerprintSHA256(key)
	}
	return ""
}

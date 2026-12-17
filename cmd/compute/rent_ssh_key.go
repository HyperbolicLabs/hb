package compute

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/sshkey"
)

type rentSSHKey struct {
	id     int
	detail string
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

	if c.sshKeyID == 0 && c.publicKey.Canonical == "" {
		switch len(keys) {
		case 0:
			return rentSSHKey{}, errors.New("no SSH public key is saved; pass `--ssh-key FILE.pub` to save and authorize one")
		case 1:
			return savedRentSSHKey(keys[0])
		default:
			return rentSSHKey{}, errors.New("multiple SSH keys are saved; run `hb ssh-key ls` and select one with --ssh-key-id, or pass --ssh-key FILE.pub")
		}
	}

	var match *hyperbolic.SSHKeyWithLiveRentalCount
	for i := range keys {
		k := &keys[i]
		if c.sshKeyID != 0 {
			if k.ID != c.sshKeyID {
				continue
			}
		} else if parsed, err := sshkey.Parse(k.PublicKey); err != nil || parsed.Canonical != c.publicKey.Canonical {
			continue
		}
		if match != nil {
			return rentSSHKey{}, errors.New("more than one saved SSH key matches; run `hb ssh-key ls` and select a unique key with --ssh-key-id")
		}
		match = k
	}
	if match != nil {
		return savedRentSSHKey(*match)
	}
	if c.sshKeyID != 0 {
		return rentSSHKey{}, fmt.Errorf("SSH key ID %d is not saved on this account; run `hb ssh-key ls`", c.sshKeyID)
	}
	detail := fmt.Sprintf("Save public key %q (%s) to your account and authorize it on this machine.", filepath.Base(c.sshKey), c.publicKey.Fingerprint)
	return rentSSHKey{detail: detail}, nil
}

func savedRentSSHKey(k hyperbolic.SSHKeyWithLiveRentalCount) (rentSSHKey, error) {
	if k.ID <= 0 {
		return rentSSHKey{}, errors.New("the API returned a saved SSH key without a valid ID; check `hb ssh-key ls`")
	}
	detail := fmt.Sprintf("Authorize saved SSH key ID %d", k.ID)
	if name := k.Name.GetOrEmpty(); name != "" {
		detail += fmt.Sprintf(" (%q)", name)
	}
	if public, err := sshkey.Parse(k.PublicKey); err == nil {
		detail += " " + public.Fingerprint
	}
	return rentSSHKey{id: k.ID, detail: detail + " on this machine."}, nil
}

func (c *rentCommander) authorizeSSHKey(ctx context.Context, key rentSSHKey) (int, error) {
	if key.id != 0 {
		return key.id, nil
	}
	saved, err := c.session.client.SSHKeys.Create(ctx, hyperbolic.CreateSSHKeyParams{
		Name: hyperbolic.Ptr("added by hb"), PublicKey: c.publicKey.Canonical,
	})
	if err != nil {
		err = client.RequestError(sshkey.CreateError(err))
	} else if saved == nil || saved.ID <= 0 {
		err = fmt.Errorf("API acknowledged the SSH key without a valid ID: %w", hyperbolic.ErrOutcomeUnknown)
	}
	if hyperbolic.IsOutcomeUnknown(err) {
		return 0, fmt.Errorf("could not tell whether the SSH key was saved; no machine was requested. Run `hb ssh-key ls` with the same API settings and look for %s before trying again: %w", c.publicKey.Fingerprint, err)
	}
	if err != nil {
		return 0, fmt.Errorf("could not save the SSH key; no machine was requested: %w", err)
	}
	return saved.ID, nil
}

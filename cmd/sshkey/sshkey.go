// Package sshkey manages the SSH public keys saved to a Hyperbolic account.
package sshkey

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/naja-go/naja"
)

const sshKeyShortDesc = "Manage account SSH public keys"
const sshKeyLongDesc = `Manage the SSH public keys saved to your Hyperbolic account and authorized on rentals.
This does not change the API key used by hb.`

// NewSSHKeyCmd creates the SSH public key command group.
func NewSSHKeyCmd() *naja.Command {
	cmd := &naja.Command{
		Use:   "ssh-key",
		Short: sshKeyShortDesc,
		Long:  sshKeyLongDesc,
		Example: `  hb ssh-key list --json
  hb ssh-key add ~/.ssh/id_ed25519.pub --name laptop`,
		Args: naja.NoArgs,
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(newListCmd(&listCommander{}), newAddCmd(&addCommander{}), newRenameCmd(&renameCommander{}),
		newRemoveCmd(&removeCommander{}), newAttachCmd(&attachCommander{}), newDetachCmd(&detachCommander{}))
	return cmd
}

func parseKeyID(raw string) (int, error) {
	const maxKeyID = 1<<53 - 1 // largest ID accepted by the API
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 || int64(id) > maxKeyID {
		return 0, errors.New("KEY_ID must be a positive integer from `hb ssh-key list`")
	}
	return id, nil
}

func validateName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("--name must not be empty")
	}
	if utf8.RuneCountInString(name) > 255 {
		return errors.New("--name must be at most 255 characters")
	}
	return nil
}

func validateRentalID(id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("--rental requires a rental ID")
	}
	return nil
}

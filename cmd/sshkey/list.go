package sshkey

import (
	"fmt"
	"strings"
	"text/tabwriter"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"
	"golang.org/x/crypto/ssh"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const listShortDesc = "List saved SSH public keys"
const listLongDesc = `List SSH public keys saved to your account. Pass --rental to list only the keys attached to that rental.`

type listCommander struct {
	api      command.API
	rentalID string
}

func newListCmd(c *listCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "list",
		Short: listShortDesc,
		Long:  listLongDesc,
		Args:  naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return c.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return c.run(cmd)
		},
	}
	c.api.AddFlags(cmd)
	cmd.Flags().NewVar(&c.rentalID, "rental", "", "list keys attached to this rental")
	return cmd
}

func (c *listCommander) prepare(cmd *naja.Command) error {
	if cmd.Flags().Changed("rental") {
		if err := validateRentalID(c.rentalID); err != nil {
			return err
		}
	}
	return c.api.Prepare(cmd)
}

func (c *listCommander) run(cmd *naja.Command) error {
	if cmd.Flags().Changed("rental") {
		return c.listForRental(cmd)
	}
	keys, err := c.api.Client.SSHKeys.List(cmd.Context())
	if err != nil {
		return command.APIError("list SSH keys", err)
	}
	if c.api.JSON() {
		if keys == nil {
			keys = []hyperbolic.SSHKeyWithLiveRentalCount{}
		}
		return command.WriteJSON(cmd, keys)
	}
	if len(keys) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No saved SSH keys.")
		return err
	}
	table := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(table, "ID\tNAME\tFINGERPRINT\tLIVE RENTALS"); err != nil {
		return err
	}
	for _, key := range keys {
		if _, err := fmt.Fprintf(table, "%d\t%q\t%s\t%d\n", key.ID, key.Name.GetOrEmpty(), keyFingerprint(key.PublicKey), key.LiveRentalCount); err != nil {
			return err
		}
	}
	return table.Flush()
}

func (c *listCommander) listForRental(cmd *naja.Command) error {
	keys, err := c.api.Client.SSHKeys.ListForRental(cmd.Context(), hyperbolic.ListRentalSSHKeysParams{RentalID: c.rentalID})
	if err != nil {
		return command.APIError("list rental SSH keys", err)
	}
	if c.api.JSON() {
		if keys == nil {
			keys = []hyperbolic.SSHKey{}
		}
		return command.WriteJSON(cmd, keys)
	}
	if len(keys) == 0 {
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "No SSH keys attached to rental %q.\n", c.rentalID)
		return err
	}

	table := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(table, "ID\tNAME\tFINGERPRINT"); err != nil {
		return err
	}
	for _, key := range keys {
		if _, err := fmt.Fprintf(table, "%d\t%q\t%s\n", key.ID, key.Name.GetOrEmpty(), keyFingerprint(key.PublicKey)); err != nil {
			return err
		}
	}
	return table.Flush()
}

func keyFingerprint(publicKey string) string {
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(strings.TrimSpace(publicKey)))
	if err != nil {
		return "-"
	}
	return ssh.FingerprintSHA256(key)
}

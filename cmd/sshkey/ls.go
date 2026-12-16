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

const lsShortDesc = "List saved SSH public keys"
const lsLongDesc = `List SSH public keys saved to your account. Pass --machine to list only the keys attached to that machine.`

type lsCommander struct {
	api       command.API
	machineID string
}

// NewLsCmd creates the SSH key ls command.
func NewLsCmd() *naja.Command { return newLsCmd(&lsCommander{}) }

func newLsCmd(c *lsCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   lsShortDesc,
		Long:    lsLongDesc,
		Args:    naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return c.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return c.run(cmd)
		},
	}
	c.api.AddFlags(cmd)
	cmd.Flags().NewVar(&c.machineID, "machine", "", "machine ID to filter attached keys")
	return cmd
}

func (c *lsCommander) prepare(cmd *naja.Command) error {
	if cmd.Flags().Changed("machine") {
		if err := validateMachineID(c.machineID); err != nil {
			return err
		}
	}
	return c.api.Prepare(cmd)
}

func (c *lsCommander) run(cmd *naja.Command) error {
	if cmd.Flags().Changed("machine") {
		return c.listForMachine(cmd)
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
	if _, err := fmt.Fprintln(table, "ID\tNAME\tFINGERPRINT\tLIVE MACHINES"); err != nil {
		return err
	}
	for _, key := range keys {
		if _, err := fmt.Fprintf(table, "%d\t%q\t%s\t%d\n", key.ID, key.Name.GetOrEmpty(), keyFingerprint(key.PublicKey), key.LiveRentalCount); err != nil {
			return err
		}
	}
	return table.Flush()
}

func (c *lsCommander) listForMachine(cmd *naja.Command) error {
	keys, err := c.api.Client.SSHKeys.ListForRental(cmd.Context(), hyperbolic.ListRentalSSHKeysParams{RentalID: c.machineID})
	if err != nil {
		return command.APIError("list machine SSH keys", err)
	}
	if c.api.JSON() {
		if keys == nil {
			keys = []hyperbolic.SSHKey{}
		}
		return command.WriteJSON(cmd, keys)
	}
	if len(keys) == 0 {
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "No SSH keys attached to machine %q.\n", c.machineID)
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

// Package account holds read-only commands for the authenticated account.
package account

import "github.com/naja-go/naja"

const accountShortDesc = "Inspect your Hyperbolic account"

const accountLongDesc = `Inspect the identity, balance and API key metadata for the authenticated account.

Use hb key to manage the local credential instead.`

// NewAccountCmd creates the account command. Run bare, it prints help.
func NewAccountCmd() *naja.Command {
	cmd := &naja.Command{
		Use:   "account",
		Short: accountShortDesc,
		Long:  accountLongDesc,
		Args:  naja.NoArgs,
		RunE:  func(cmd *naja.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(NewWhoamiCmd(), NewBalanceCmd(), NewAPIKeysCmd())
	return cmd
}

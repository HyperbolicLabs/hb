// Package account manages the local API key and inspects the authenticated account.
package account

import (
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd/account/key"
)

const accountShortDesc = "Choose an account, check identity or balance, or manage an API key"

const accountLongDesc = `Sign in with hb login, save an API key with hb account key set, or set
HYPERBOLIC_API_KEY. Removing a saved key does not revoke it on Hyperbolic.`

// NewAccountCmd creates the account command. Run bare, it prints help.
func NewAccountCmd() *naja.Command {
	cmd := &naja.Command{
		Use:   "account",
		Short: accountShortDesc,
		Long:  accountLongDesc,
		Args:  naja.NoArgs,
		RunE:  func(cmd *naja.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddGroup(&naja.Group{ID: "local", Title: "On this computer:"}, &naja.Group{ID: "remote", Title: "On Hyperbolic:"})
	for _, sub := range []*naja.Command{key.NewKeyCmd(), newContextCmd()} {
		sub.GroupID = "local"
		cmd.AddCommand(sub)
	}
	for _, sub := range []*naja.Command{NewWhoamiCmd(), NewBalanceCmd(), NewAPIKeysCmd()} {
		sub.GroupID = "remote"
		cmd.AddCommand(sub)
	}
	return cmd
}

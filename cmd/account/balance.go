package account

import (
	"fmt"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const balanceShortDesc = "Show the account's credit balance"
const balanceLongDesc = `Show the account's credit balance and maximum overdraft.

Text shows US dollars. JSON reports balanceCents and maxOverdraftCents.`

type balanceCommander struct{ command.API }

// NewBalanceCmd creates the command that shows the account's credit balance.
func NewBalanceCmd() *naja.Command {
	return newBalanceCmd(&balanceCommander{})
}

func newBalanceCmd(cmder *balanceCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "balance",
		Short:   balanceShortDesc,
		Long:    balanceLongDesc,
		Example: "  hb account balance --json",
		Args:    naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error { return cmder.Prepare(cmd) },
		RunE:    func(cmd *naja.Command, _ []string) error { return cmder.run(cmd) },
	}
	cmder.AddFlags(cmd)
	return cmd
}

func (c *balanceCommander) run(cmd *naja.Command) error {
	balance, err := c.Client.Balances.Get(cmd.Context())
	if err != nil {
		return command.APIError("get account balance", err)
	}
	if c.JSON() {
		return command.WriteJSON(cmd, balance)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Balance: %.2f USD\nMaximum overdraft: %.2f USD\n",
		balance.BalanceCents/100, balance.MaxOverdraftCents/100)
	return err
}

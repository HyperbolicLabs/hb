package account

import (
	"fmt"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/command"
)

const whoamiShortDesc = "Show the authenticated user and effective account"
const whoamiLongDesc = `Show the profile and effective account for the current credential.`

type whoamiCommander struct{ command.API }

// NewWhoamiCmd creates the command that shows the authenticated user.
func NewWhoamiCmd() *naja.Command {
	return newWhoamiCmd(&whoamiCommander{})
}

func newWhoamiCmd(cmder *whoamiCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "whoami",
		Short:   whoamiShortDesc,
		Long:    whoamiLongDesc,
		Example: "  hb account whoami --json",
		Args:    naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error { return cmder.Prepare(cmd) },
		RunE:    func(cmd *naja.Command, _ []string) error { return cmder.run(cmd) },
	}
	cmder.AddFlags(cmd)
	return cmd
}

func (c *whoamiCommander) run(cmd *naja.Command) error {
	user, account, raw, err := client.CurrentAccount(cmd.Context(), c.Client)
	if err != nil {
		return command.APIError("get current user", err)
	}
	if c.JSON() {
		return command.WriteJSON(cmd, raw)
	}
	identity := user.Email
	if name := user.Name.GetOrEmpty(); name != "" {
		identity = fmt.Sprintf("%s <%s>", name, user.Email)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "User: %s\nUser ID: %s\nRole: %s\nAccount: %s\n", identity, user.ID, user.Role, account.Label())
	return err
}

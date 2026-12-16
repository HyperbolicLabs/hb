package account

import (
	"fmt"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
)

const whoamiShortDesc = "Show the user authenticated by the API key"
const whoamiLongDesc = `Show the profile of the user authenticated by the API key.`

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
	user, err := c.Client.Users.Me(cmd.Context())
	if err != nil {
		return command.APIError("get current user", err)
	}
	if c.JSON() {
		return command.WriteJSON(cmd, user)
	}
	identity := user.Email
	if name := user.Name.GetOrEmpty(); name != "" {
		identity = fmt.Sprintf("%s <%s>", name, user.Email)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "User: %s\nUser ID: %s\nRole: %s\n", identity, user.ID, user.Role)
	return err
}

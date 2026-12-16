package account

import (
	"fmt"
	"time"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const apiKeysShortDesc = "List API key metadata, without secrets"
const apiKeysLongDesc = `List API key metadata for the authenticated account, including public IDs,
last four characters, and creation and revocation times. No secrets are shown.`

type apiKeysCommander struct{ command.API }

// NewAPIKeysCmd creates the command that lists API key metadata.
func NewAPIKeysCmd() *naja.Command {
	return newAPIKeysCmd(&apiKeysCommander{})
}

func newAPIKeysCmd(cmder *apiKeysCommander) *naja.Command {
	cmd := &naja.Command{
		Use:     "api-keys",
		Short:   apiKeysShortDesc,
		Long:    apiKeysLongDesc,
		Example: "  hb account api-keys --json",
		Args:    naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error { return cmder.Prepare(cmd) },
		RunE:    func(cmd *naja.Command, _ []string) error { return cmder.run(cmd) },
	}
	cmder.AddFlags(cmd)
	return cmd
}

func (c *apiKeysCommander) run(cmd *naja.Command) error {
	keys, err := c.Client.APIKeys.List(cmd.Context())
	if err != nil {
		return command.APIError("list API keys", err)
	}
	if c.JSON() {
		if keys == nil {
			keys = []hyperbolic.APIKey{}
		}
		// Only encode the SDK's metadata model, never a raw API key response.
		return command.WriteJSON(cmd, keys)
	}
	out := cmd.OutOrStdout()
	if len(keys) == 0 {
		_, err := fmt.Fprintln(out, "No API keys found.")
		return err
	}
	columns := []ui.Column{{Header: "PUBLIC ID"}, {Header: "ENDING"}, {Header: "CREATED"}, {Header: "REVOKED"}}
	rows := make([][]ui.Cell, 0, len(keys))
	for _, key := range keys {
		revoked := ui.NotApplicable
		if at, err := key.RevokedAt.Get(); err == nil {
			revoked = ui.Cell{Text: at.UTC().Format(time.RFC3339)}
		}
		rows = append(rows, []ui.Cell{
			{Text: key.PublicID},
			{Text: "..." + key.Last4},
			{Text: key.CreatedAt.UTC().Format(time.RFC3339)},
			revoked,
		})
	}
	_, err = fmt.Fprintln(out, ui.Table(columns, rows, false))
	return err
}

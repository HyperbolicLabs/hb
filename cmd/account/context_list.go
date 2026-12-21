package account

import (
	"fmt"
	"slices"
	"text/tabwriter"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/config"
)

const contextListShortDesc = "List authorized accounts and the active selection"
const contextListLongDesc = `List Personal and work accounts authorized for this CLI, not all your organization memberships.`

type contextListCommander struct {
	contextEndpoint
	command.Output
}

type contextRow struct {
	ID        string         `json:"id"`
	Account   config.Account `json:"account"`
	Active    bool           `json:"active"`
	Available bool           `json:"available"`
}

func newContextListCmd() *naja.Command { return newContextListCommander(&contextListCommander{}) }

func newContextListCommander(c *contextListCommander) *naja.Command {
	cmd := &naja.Command{
		Use: "list", Short: contextListShortDesc, Long: contextListLongDesc, Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			if err := c.Prepare(cmd); err != nil {
				return err
			}
			return c.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	c.addFlags(cmd)
	c.AddFlags(cmd)
	return cmd
}

func (c *contextListCommander) run(cmd *naja.Command) error {
	key, _, err := config.APIKey()
	if err != nil {
		return err
	}
	result := struct {
		APIKeyActive bool         `json:"apiKeyActive"`
		Contexts     []contextRow `json:"contexts"`
	}{APIKeyActive: key != "", Contexts: []contextRow{}}
	a, err := config.LoadAccounts(c.url)
	if err != nil {
		return err
	}
	if len(a.Grants) == 0 && a.Active == "" && key == "" {
		g, err := inspectLegacy(cmd, c.url)
		if err != nil {
			return command.APIError("verify previous sign-in", err)
		}
		if g != nil {
			result.Contexts = append(result.Contexts, contextRow{g.Account.ID(), g.Account, true, true})
		}
	}
	ids := make([]string, 0, len(a.Grants)+1)
	for id := range a.Grants {
		ids = append(ids, id)
	}
	if a.Active != "" && a.Grants[a.Active] == nil && !slices.Contains(ids, a.Active) {
		ids = append(ids, a.Active)
	}
	slices.Sort(ids)
	for _, id := range ids {
		g := a.Grants[id]
		row := contextRow{ID: id, Active: key == "" && id == a.Active}
		if g != nil {
			row.Account = g.Account
			if key == "" {
				account, err := client.CheckGrant(cmd.Context(), c.url, id, g.LoginID)
				if err != nil {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Could not verify %s: %v\n", g.Account.Label(), err)
				} else {
					row.Account, row.Available = account, true
				}
			}
		}
		result.Contexts = append(result.Contexts, row)
	}
	if c.JSON() {
		return command.WriteJSON(cmd, result)
	}
	if key != "" {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "An API key overrides saved sign-ins. Run `hb account context` to see its account.")
	}
	if len(result.Contexts) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No saved account contexts. Run `hb login` or `hb login --orgs`.")
		return err
	}
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "CURRENT\tACCOUNT\tSELECTOR\tSTATUS")
	for _, row := range result.Contexts {
		mark, status := "", "unavailable"
		if row.Active {
			mark = "*"
		}
		if row.Available {
			status = "ready"
		} else if key != "" {
			status = "not checked (API key active)"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%q\t%s\n", mark, row.Account.Label(), row.ID, status)
	}
	return w.Flush()
}

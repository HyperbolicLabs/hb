package compute

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/rental"
	"github.com/HyperbolicLabs/hb/internal/sshcmd"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const historyShortDesc = "List recently ended machines"

const historyLongDesc = `List one page of ended machines, most recently ended first. Use --spot for
spot machines, hb compute show ID for interruption details and --cursor
with the same filters and limit to continue to the next page.`

const defaultHistoryLimit = 25

type historyCommander struct {
	session session
	output  command.Output
	spot    bool
	limit   int
	cursor  string

	params         hyperbolic.ListRentalHistoryParams
	explicitAPIURL bool
}

// NewHistoryCmd creates the ended machines command.
func NewHistoryCmd() *naja.Command { return newHistoryCmd(&historyCommander{}) }

func newHistoryCmd(cmder *historyCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "history",
		Short: historyShortDesc,
		Long:  historyLongDesc,
		Example: `  hb compute history --spot
  hb compute history --spot --limit 10 --json`,
		Args: naja.NoArgs,
		PreRunE: func(cmd *naja.Command, _ []string) error {
			return cmder.prepare(cmd)
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.session.addFlags(cmd)
	cmder.output.AddFlags(cmd)
	flags := cmd.Flags()
	flags.NewVar(&cmder.spot, "spot", false, "list only ended spot machines")
	flags.NewVar(&cmder.limit, "limit", defaultHistoryLimit, "maximum machines on this page (1–100)")
	flags.NewVar(&cmder.cursor, "cursor", "", "continue from a cursor returned by the previous page")
	return cmd
}

func (c *historyCommander) prepare(cmd *naja.Command) error {
	flags := cmd.Flags()
	c.explicitAPIURL = flags.Changed("api-url")
	c.params = hyperbolic.ListRentalHistoryParams{Limit: hyperbolic.Ptr(c.limit)}
	if c.spot {
		c.params.TermType = hyperbolic.Ptr(hyperbolic.TermTypeSpot)
	}
	if flags.Changed("cursor") {
		c.params.Cursor = hyperbolic.Ptr(c.cursor)
	}
	// Naja keeps bound flag values between executions.
	defer func() {
		c.spot, c.limit, c.cursor = false, defaultHistoryLimit, ""
		for _, name := range []string{"spot", "limit", "cursor", "api-url"} {
			flags.Lookup(name).Changed = false
		}
	}()
	if err := c.output.Prepare(cmd); err != nil {
		return err
	}
	if c.limit < 1 || c.limit > 100 {
		return errors.New("--limit must be between 1 and 100")
	}
	if utf8.RuneCountInString(c.cursor) > 512 {
		return errors.New("--cursor must be at most 512 characters")
	}
	if err := c.session.prepare(cmd); err != nil {
		return err
	}
	c.session.styled = !c.output.JSON() && ui.Styled(cmd.OutOrStdout())
	return nil
}

func (c *historyCommander) run(cmd *naja.Command) error {
	var page *hyperbolic.RentalHistoryPage
	if err := c.session.call(cmd.Context(), "Loading machine history", func(ctx context.Context) (err error) {
		page, err = rental.History(ctx, c.session.client, c.params)
		return err
	}); err != nil {
		return err
	}
	if c.output.JSON() {
		return command.WriteJSON(cmd, page)
	}
	result := "No ended machines on this page."
	if len(page.Items) != 0 {
		result = historyTable(page.Items, c.session.styled)
	}
	if err := printLine(cmd.OutOrStdout(), result); err != nil {
		return err
	}
	if cursor := page.NextCursor.GetOrEmpty(); cursor != "" {
		c.session.say(cmd.ErrOrStderr(), ui.Muted, c.nextPageHint(cursor))
	}
	return nil
}

func (c *historyCommander) nextPageHint(cursor string) string {
	// Never echo API-supplied control characters to a terminal.
	if strings.ContainsFunc(cursor, unicode.IsControl) {
		return "More results: use --json to read the next cursor."
	}
	args := []string{"hb", "compute", "history"}
	if c.params.TermType != nil {
		args = append(args, "--spot")
	}
	args = append(args, "--limit", strconv.Itoa(*c.params.Limit), "--cursor="+cursor)
	if c.explicitAPIURL {
		args = append(args, "--api-url", c.session.apiURL)
	}
	return "Next page: " + sshcmd.Quote(args)
}

func historyTable(machines []hyperbolic.HistoricalRental, styled bool) string {
	columns := []ui.Column{
		{Header: "ID"}, {Header: "LABEL"}, {Header: "GPUS"}, {Header: "REGION"},
		{Header: "TERM"}, {Header: "ENDED AT"},
	}
	rows := make([][]ui.Cell, 0, len(machines))
	for _, r := range machines {
		term, _ := rentalTermCells(r.CurrentTerm)
		ended := ui.NotApplicable
		if !r.TerminatedAt.IsZero() {
			ended = ui.Cell{Text: r.TerminatedAt.UTC().Format(time.RFC3339)}
		}
		rows = append(rows, []ui.Cell{
			{Text: r.RentalID, Tone: ui.Strong},
			{Text: machineLabel(r.Label.GetOrEmpty())},
			{Text: fmt.Sprintf("%dx %s", r.GPUCount, r.GPUType)},
			{Text: r.Region},
			term,
			ended,
		})
	}
	return ui.Table(columns, rows, styled)
}

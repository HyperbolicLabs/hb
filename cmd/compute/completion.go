package compute

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/rental"
)

// completeMachineID suggests active rental IDs only in the first argument. Naja
// parses flags but skips PreRunE for completions, so prepare the API session
// here too. Never run the command, prompt, or send errors to the shell.
func completeMachineID(cmd *naja.Command, args []string, prefix string) ([]naja.Completion, naja.ShellCompDirective) {
	const directive = naja.ShellCompDirectiveNoFileComp
	if len(args) != 0 {
		return nil, directive
	}
	apiURL, err := config.ResolveAPIURL(cmd, cmd.Flags().Lookup("api-url").Value.String())
	if err != nil {
		return nil, directive
	}
	selector, err := config.ContextFlag(cmd)
	if err != nil {
		return nil, directive
	}
	resolved, err := client.ResolveContext(apiURL, client.AuthCachedOnly, selector)
	if err != nil {
		return nil, directive
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), time.Second)
	defer cancel()
	active, err := rental.Active(ctx, resolved.Client, nil)
	if err != nil {
		return nil, directive
	}
	var matches []naja.Completion
	for _, r := range active {
		id := r.RentalID
		if strings.HasPrefix(id, prefix) && shellID.MatchString(id) {
			matches = append(matches, id)
		}
	}
	return matches, directive
}

// Completion results are inserted into a command line. Never emit shell
// syntax, arbitrary labels, or terminal controls from the API.
var shellID = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_-]*$`)

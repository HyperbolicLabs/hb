package command_test

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/config"
)

func TestAPIOutputFlags(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "fixture-key")
	t.Setenv(config.EnvAPIURL, "")
	var api command.API
	cmd := &naja.Command{
		Use:           "fixture",
		SilenceErrors: true,
		SilenceUsage:  true,
		PreRunE:       func(cmd *naja.Command, _ []string) error { return api.Prepare(cmd) },
		Run:           func(*naja.Command, []string) {},
	}
	api.AddFlags(cmd)
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	// Reuse the command to check that a previous format choice cannot leak.
	for _, tc := range []struct {
		name string
		args []string
		json bool
		err  string
	}{
		{name: "default"},
		{name: "json", args: []string{"--json"}, json: true},
		{name: "legacy text after json", args: []string{"--output", "text"}},
		{name: "legacy json", args: []string{"--output=json"}, json: true},
		{name: "default after legacy json"},
		{name: "both request json", args: []string{"--output", "json", "--json"}, json: true},
		{name: "both request text", args: []string{"--json=false", "--output", "text"}},
		{name: "conflicting text", args: []string{"--json", "--output", "text"}, err: "select different output formats"},
		{name: "conflicting json", args: []string{"--output", "json", "--json=false"}, err: "select different output formats"},
		{name: "empty legacy format", args: []string{"--output="}, err: `unknown output format ""`},
		{name: "invalid bool", args: []string{"--json=always"}, err: "--json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd.SetArgs(append([]string{}, tc.args...))
			err := cmd.Execute()
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("error = %v; want %q", err, tc.err)
				}
				return
			}
			if err != nil || api.JSON() != tc.json {
				t.Fatalf("JSON = %t, error = %v; want JSON = %t without error", api.JSON(), err, tc.json)
			}
		})
	}
}

func TestAPIHelpShowsOnlyCanonicalOutputFlag(t *testing.T) {
	var api command.API
	cmd := &naja.Command{Use: "fixture", Run: func(*naja.Command, []string) {}}
	api.AddFlags(cmd)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "--json") || strings.Contains(got, "--output") {
		t.Errorf("help should show --json but not --output: %q", got)
	}
}

type uncheckedTerminal struct {
	*os.File
	t *testing.T
}

func (f uncheckedTerminal) Fd() uintptr {
	f.t.Fatal("JSON confirmation checked for a terminal")
	return 0
}

func TestConfirmInJSONNeverPrompts(t *testing.T) {
	cmd := &naja.Command{}
	cmd.SetIn(uncheckedTerminal{t: t})
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	if err := command.Confirm(cmd, true, false, "Delete a volume?"); err == nil || !strings.Contains(err.Error(), "pass --yes") {
		t.Fatalf("error = %v; want confirmation required", err)
	}
	if err := command.Confirm(cmd, true, true, "Delete a volume?"); err != nil {
		t.Fatalf("confirmation with --yes failed: %v", err)
	}
	if got := stderr.String(); got != "" {
		t.Errorf("unexpected confirmation prompt: %q", got)
	}
}

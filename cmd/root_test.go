package cmd_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/HyperbolicLabs/hb/cmd"
)

func TestRootCommand(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"banner", nil, []string{"Hyperbolic CLI", "hb gpus h100", "hb account key set", "hb rent h100", "hb status", "hb --help"}},
		{"help", []string{"--help"}, []string{"The Hyperbolic CLI", "account", "gpus", "rent", "ssh-key", "version", "volume"}},
		{"remote actions", []string{"help"}, []string{"ssh ID", "exec ID", "forward ID", "cp SRC DST", "terminate ID"}},
		{"rent", []string{"rent", "--help"}, []string{"hb rent MODEL", "--ssh-key-id", "--yes", "--wait"}},
		{"status", []string{"status", "--help"}, []string{"hb status [ID]", "--json"}},
		{"wait", []string{"wait", "--help"}, []string{"hb wait ID", "--timeout", "--json"}},
		{"terminate", []string{"terminate", "--help"}, []string{"hb terminate ID", "--yes", "--json"}},
		{"account help", []string{"account"}, []string{"hb account [command]", "On this computer:", "On Hyperbolic:", "whoami", "balance", "api-keys"}},
		{"key help", []string{"account", "key", "--help"}, []string{"hb account key set", "hb account key remove"}},
		{"volume help", []string{"volume"}, []string{"hb volume", "options", "list", "create", "update", "attach", "delete"}},
		{"version flag", []string{"--version"}, []string{"dev\n"}},
		{"version", []string{"version"}, []string{"Version: ", "Sha: ", "Built at: "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			root := cmd.NewRootCmd()
			root.SetArgs(append([]string{}, tc.args...))
			root.SetOut(&stdout)
			root.SetErr(&stderr)
			if err := root.Execute(); err != nil {
				t.Fatalf("Execute() = %v", err)
			}
			if stderr.Len() != 0 {
				t.Errorf("unexpected stderr: %q", stderr.String())
			}
			for _, text := range tc.want {
				if !strings.Contains(stdout.String(), text) {
					t.Errorf("stdout %q does not contain %q", stdout.String(), text)
				}
			}
		})
	}
}

func TestRootHelpFollowsRentalWorkflow(t *testing.T) {
	var out bytes.Buffer
	root := cmd.NewRootCmd()
	root.SetArgs([]string{"--help"})
	root.SetOut(&out)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	rest := out.String()
	for _, next := range []string{"Rentals", "gpus", "rent ", "status", "wait", "terminate", "Work on a rental", "ssh ID", "Access and resources", "Environment:"} {
		var found bool
		_, rest, found = strings.Cut(rest, next)
		if !found {
			t.Fatalf("missing or misplaced %q in help:\n%s", next, out.String())
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	var out bytes.Buffer
	root := cmd.NewRootCmd()
	root.SetArgs([]string{"bogus"})
	root.SetOut(&out)
	root.SetErr(&out)
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), `unknown command "bogus"`) {
		t.Errorf("Execute() = %v", err)
	}
}

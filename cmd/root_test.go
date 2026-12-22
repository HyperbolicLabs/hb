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
		{"banner", nil, []string{"Hyperbolic CLI", "dev", "hb compute discover h100", "hb login", "hb account key set", "hb compute rent h100", "hb compute ls", "hb --help"}},
		{"help", []string{"--help"}, []string{"The Hyperbolic CLI", "Services:", "compute", "kubernetes", "Access and resources:", "account", "login", "logout", "ssh-key", "volume", "CLI:", "version", "completion", "HYPERBOLIC_OIDC_ISSUER", "HYPERBOLIC_OIDC_CLIENT_ID"}},
		{"compute", []string{"compute"}, []string{"hb compute [command]", "Availability:", "discover", "Manage:", "rent", "ls", "history", "show", "wait", "terminate", "Connect:", "ssh", "exec", "cp", "forward"}},
		{"kubernetes", []string{"kubernetes"}, []string{"hb kubernetes [command]", "Inspect:", "ls", "show", "gpu-offers", "options", "kubeconfig", "Manage:", "create", "rename", "scale", "delete"}},
		{"discover", []string{"compute", "discover", "--help"}, []string{"hb compute discover [MODEL]", "--spot", "--notify"}},
		{"account help", []string{"account"}, []string{"hb account [command]", "On this computer:", "On Hyperbolic:", "whoami", "balance", "api-keys"}},
		{"key help", []string{"account", "key", "--help"}, []string{"hb account key set", "hb account key remove"}},
		{"volume help", []string{"volume"}, []string{"hb volume", "options", "ls", "create", "update", "attach", "delete"}},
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

func TestComputeOwnsMachineCommands(t *testing.T) {
	root := cmd.NewRootCmd()
	for _, verb := range []string{"discover", "rent", "ls", "list", "show", "wait", "terminate", "ssh", "exec", "cp", "forward"} {
		leaf, _, err := root.Find([]string{"compute", verb})
		if err != nil || leaf.Parent() == nil || leaf.Parent().Name() != "compute" {
			t.Errorf("hb compute %s is not a compute command", verb)
		}
		if child, _, _ := root.Find([]string{verb}); child != root {
			t.Errorf("%s is also registered at the root", verb)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	for _, args := range [][]string{{"bogus"}, {"compute", "bogus"}} {
		var out bytes.Buffer
		root := cmd.NewRootCmd()
		root.SetArgs(args)
		root.SetOut(&out)
		root.SetErr(&out)
		if err := root.Execute(); err == nil || !strings.Contains(err.Error(), `unknown command "bogus"`) {
			t.Errorf("Execute(%q) = %v", args, err)
		}
	}
}

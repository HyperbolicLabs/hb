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
		{"help", []string{"--help"}, []string{"The Hyperbolic CLI", "version"}},
		{"version", []string{"version"}, []string{"Version: ", "Sha: ", "Built at: "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			root := cmd.NewRootCmd()
			root.SetArgs(tc.args)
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

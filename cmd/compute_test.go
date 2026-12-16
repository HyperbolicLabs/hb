package cmd_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"

	"github.com/HyperbolicLabs/hb/cmd"
	"github.com/HyperbolicLabs/hb/internal/config"
)

// Exercise the documented shell workflow through the actual command tree.
func TestComputeWorkflow(t *testing.T) {
	srv := hyperbolictest.NewServer(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIURL, srv.URL)
	t.Setenv(config.EnvAPIKey, "")
	hb := func(args ...string) string {
		t.Helper()
		root := cmd.NewRootCmd()
		var stdout, stderr bytes.Buffer
		root.SetArgs(append([]string{"compute"}, args...))
		root.SetIn(strings.NewReader(""))
		root.SetOut(&stdout)
		root.SetErr(&stderr)
		if err := root.ExecuteContext(t.Context()); err != nil {
			t.Fatalf("hb compute %q: %v (%s)", args, err, &stderr)
		}
		return stdout.String()
	}
	if offers := hb("discover", "h100", "--count", "1"); !strings.Contains(offers, "$2.75") {
		t.Fatalf("unexpected price: %s", offers)
	}
	t.Setenv(config.EnvAPIKey, srv.APIKey)
	id := strings.TrimSpace(hb("rent", "h100", "--yes"))
	for _, name := range []string{"ls", "list"} {
		var machines []struct {
			ID string `json:"rentalId"`
		}
		out := hb(name, "--json")
		if err := json.Unmarshal([]byte(out), &machines); err != nil || len(machines) != 1 || machines[0].ID != id {
			t.Fatalf("%s did not return the new machine %q: %s", name, id, out)
		}
	}
	if details := hb("show", id); !strings.Contains(details, id) {
		t.Fatalf("missing machine ID in details: %s", details)
	}
	hb("terminate", id, "--yes")
	if out := hb("ls", "--json"); strings.TrimSpace(out) != "[]" {
		t.Fatalf("expected no active machines after termination, got %s", out)
	}
}

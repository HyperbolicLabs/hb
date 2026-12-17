package cmd_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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

func TestComputeHistoryToShowWorkflow(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "test-key")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("expected authenticated GET")
		}
		switch r.URL.Path {
		case "/v2/on-demand/rentals/history":
			if r.URL.Query().Get("termType") != "spot" {
				t.Error("expected history request filtered by spot")
			}
			_, _ = io.WriteString(w, `{"items":[{"rentalId":"r_interrupted"}],"nextCursor":null,"totalCount":1}`)
		case "/v2/on-demand/rental":
			if r.URL.Query().Get("rentalId") != "r_interrupted" {
				t.Error("expected lookup of ID from history")
			}
			_, _ = io.WriteString(w, `{"state":"terminated","rental":{"rentalId":"r_interrupted","spotInterruption":{"interruptAt":"2026-12-11T09:59:45Z","interruptedAt":"2026-12-11T10:00:00Z"}}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	hb := func(args ...string) string {
		t.Helper()
		root := cmd.NewRootCmd()
		var stdout, stderr bytes.Buffer
		root.SetArgs(append(append([]string{"compute"}, args...), "--api-url", server.URL))
		root.SetIn(strings.NewReader(""))
		root.SetOut(&stdout)
		root.SetErr(&stderr)
		if err := root.ExecuteContext(t.Context()); err != nil {
			t.Fatalf("hb compute %q: %v (%s)", args, err, &stderr)
		}
		return stdout.String()
	}
	var history struct {
		Items []struct {
			ID string `json:"rentalId"`
		} `json:"items"`
	}
	out := hb("history", "--spot", "--json")
	if err := json.Unmarshal([]byte(out), &history); err != nil || len(history.Items) != 1 {
		t.Fatalf("unexpected history: %s (%v)", out, err)
	}
	if details := hb("show", history.Items[0].ID); !strings.Contains(details, "Spot interruption occurred at: 2026-12-11T10:00:00Z") {
		t.Fatalf("missing interruption details: %s", details)
	}
}

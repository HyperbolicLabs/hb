package cmd_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd"
	"github.com/HyperbolicLabs/hb/internal/config"
)

func TestPreviewCannotConfirmLaterWrite(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "test-key")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	t.Setenv(config.EnvAPIURL, srv.URL)

	for _, args := range [][]string{
		{naja.ShellCompRequestCmd, "volume", "delete", "--yes", ""},
		{naja.ShellCompNoDescRequestCmd, "volume", "delete", "--yes", "--"},
		{"volume", "delete", "--yes", "--help"},
	} {
		t.Run(args[0], func(t *testing.T) {
			root := cmd.NewRootCmd()
			root.SetIn(strings.NewReader(""))
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			root.SetArgs(args)
			if err := root.ExecuteContext(t.Context()); err != nil {
				t.Fatal(err)
			}
			root.SetArgs([]string{"volume", "delete", "vol_123"})
			if err := root.ExecuteContext(t.Context()); err == nil || !strings.Contains(err.Error(), "pass --yes") {
				t.Fatalf("delete after %q: want fresh confirmation, got %v", args, err)
			}
		})
	}
}

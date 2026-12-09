package key

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/HyperbolicLabs/hb/internal/config"
)

type unreadableInput struct {
	read bool
}

func (r *unreadableInput) Read([]byte) (int, error) {
	r.read = true
	return 0, errors.New("input should not have been read")
}

func TestSetPreparationRejectsUnsafeURLBeforeReadingKey(t *testing.T) {
	_, requests := setup(t, http.StatusOK)
	var input unreadableInput
	var out bytes.Buffer
	cmd := NewKeyCmd()
	cmd.SetArgs([]string{"set", "--api-url", "http://remote.example.com"})
	cmd.SetIn(&input)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "refusing plaintext") {
		t.Fatalf("Execute() = %v, want unsafe URL rejection", err)
	}
	if input.read || requests.Load() != 0 {
		t.Fatal("read or sent credentials before validating the API URL")
	}
	if key, err := config.LoadKey(); key != "" || err != nil {
		t.Fatalf("saved key = %q, %v", key, err)
	}
}

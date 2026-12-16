package compute

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestSSHWaitTimeoutHint(t *testing.T) {
	var stderr bytes.Buffer
	// A zero timeout skips the poll and exercises the hint without a request.
	_, err := (sshWait{}).wait(t.Context(), &session{}, &stderr, "rnt_1")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait() = %v; want timeout", err)
	}
	for _, want := range []string{
		"machine rnt_1 may still be billing",
		"hb compute show rnt_1",
		"hb compute wait rnt_1",
		"hb compute terminate rnt_1",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("wait() = %v; want %q", err, want)
		}
	}
	if got := stderr.String(); got != "Waiting for SSH on machine rnt_1.\n" {
		t.Errorf("stderr = %q", got)
	}
}

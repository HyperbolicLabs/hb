package notify

import (
	"slices"
	"strings"
	"testing"
)

func TestCommand(t *testing.T) {
	const title, message = "Spot", `8x h100"; do shell script "x`

	name, args := command("darwin", title, message)
	if name != "osascript" {
		t.Errorf("darwin command = %q", name)
	}
	// The message is passed as an argument, never spliced into the script.
	if !slices.Equal(args[len(args)-2:], []string{title, message}) {
		t.Errorf("darwin args = %q", args)
	}
	if script := strings.Join(args[:len(args)-2], " "); strings.Contains(script, message) {
		t.Errorf("message found in script text: %q", script)
	}

	name, args = command("linux", title, message)
	if name != "notify-send" || !slices.Equal(args, []string{"--app-name=Hyperbolic", title, message}) {
		t.Errorf("linux command = %q %q", name, args)
	}

	if name, _ := command("plan9", title, message); name != "" {
		t.Errorf("plan9 command = %q, want none", name)
	}
}

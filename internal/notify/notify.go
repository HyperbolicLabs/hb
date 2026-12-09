// Package notify sends desktop notifications.
package notify

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"time"
)

const timeout = 5 * time.Second

// Send shows a desktop notification, using osascript on macOS and
// notify-send on Linux. It returns errors.ErrUnsupported anywhere else.
func Send(ctx context.Context, title, message string) error {
	name, args := command(runtime.GOOS, title, message)
	if name == "" {
		return errors.ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Run()
}

// command returns the program that notifies on goos, or "" when there is none.
// Title and message travel as arguments, never inside the script text, so
// nothing in them is run as code.
func command(goos, title, message string) (string, []string) {
	switch goos {
	case "darwin":
		return "osascript", []string{
			"-e", "on run argv",
			"-e", `display notification (item 2 of argv) with title (item 1 of argv) sound name "Glass"`,
			"-e", "end run",
			title, message,
		}
	case "linux":
		return "notify-send", []string{"--app-name=Hyperbolic", title, message}
	default:
		return "", nil
	}
}

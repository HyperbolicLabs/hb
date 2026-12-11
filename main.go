// Command hb is the Hyperbolic CLI.
package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/cmd"
)

func main() {
	// Cancelling the context on Ctrl+C is what stops in-flight requests and polling loops.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := cmd.NewRootCmd().ExecuteContext(ctx)
	stop()
	if hyperbolic.IsOutcomeUnknown(err) {
		os.Exit(3)
	}
	var sshExit *exec.ExitError
	if errors.As(err, &sshExit) {
		if code := sshExit.ExitCode(); code >= 0 {
			os.Exit(code)
		}
		if status, ok := sshExit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			os.Exit(128 + int(status.Signal()))
		}
	}
	if err != nil {
		os.Exit(1)
	}
}

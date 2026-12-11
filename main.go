// Command hb is the Hyperbolic CLI.
package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/HyperbolicLabs/hb/cmd"
	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

func main() {
	// Cancelling the context on Ctrl+C is what stops in-flight requests and polling loops.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	root := cmd.NewRootCmd()
	root.SilenceErrors = true // main prints errors itself, styled
	err := root.ExecuteContext(ctx)
	stop()
	if err == nil {
		return
	}

	if host, cause, ok := client.Unreachable(err); ok {
		ui.Fail(os.Stderr, "Could not reach the Hyperbolic API at "+host+". Check your internet connection.", cause.Error())
	} else {
		ui.Fail(os.Stderr, err.Error(), "")
	}

	// hb rent exec exits with the remote command's status, so scripts can act on it.
	var coded interface{ ExitCode() int }
	if errors.As(err, &coded) && coded.ExitCode() > 0 {
		os.Exit(coded.ExitCode())
	}
	os.Exit(1)
}

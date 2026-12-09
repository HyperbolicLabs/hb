// Command hb is the Hyperbolic CLI.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/HyperbolicLabs/hb/cmd"
)

func main() {
	// Cancelling the context on Ctrl+C is what stops in-flight requests and polling loops.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := cmd.NewRootCmd().ExecuteContext(ctx)
	stop()
	if err != nil {
		os.Exit(1)
	}
}

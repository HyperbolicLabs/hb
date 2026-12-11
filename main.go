// Command hb is the Hyperbolic CLI.
package main

import (
	"context"
	"os"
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
	if err != nil {
		os.Exit(1)
	}
}

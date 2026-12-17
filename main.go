// Command hb is the Hyperbolic CLI.
package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"

	"github.com/HyperbolicLabs/hb/cmd"
	"github.com/HyperbolicLabs/hb/internal/client"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	root := cmd.NewRootCmd()
	root.SilenceErrors = true
	err := root.ExecuteContext(ctx)
	stop()
	if err == nil {
		return
	}

	// ssh and scp report their own failures; hb only passes on the status.
	var coded interface{ ExitCode() int }
	if errors.As(err, &coded) && coded.ExitCode() > 0 {
		os.Exit(coded.ExitCode())
	}
	if hyperbolic.IsOutcomeUnknown(client.RequestError(err)) {
		ui.Fail(os.Stderr, err.Error(), "")
		os.Exit(3)
	}
	if host, cause, ok := client.Unreachable(err); ok {
		ui.Fail(os.Stderr, "Could not reach the Hyperbolic API at "+host+". Check your internet connection.", cause.Error())
	} else {
		ui.Fail(os.Stderr, err.Error(), "")
	}
	os.Exit(1)
}

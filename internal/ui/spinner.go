package ui

import (
	"context"
	"errors"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2/spinner"
)

// spinDelay is how long an action runs before the spinner appears. The
// spinner asks the terminal about itself as it starts; if it exits before the
// answers arrive, they land on the shell prompt as stray characters. Quick
// actions, such as a request that fails at once offline, finish first and
// never start it.
// Once shown, the spinner stays up for minSpin so those answers arrive while
// it is still running.
const (
	spinDelay = 300 * time.Millisecond
	minSpin   = 200 * time.Millisecond
)

// Spin runs action, showing a spinner on stderr while it works when stderr
// is a terminal. Ctrl+C while the spinner is up surfaces as context.Canceled.
func Spin(ctx context.Context, title string, action func(context.Context) error) error {
	if !IsTerminal(os.Stderr) || !Styled(os.Stderr) {
		return action(ctx)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- action(ctx) }()

	select {
	case err := <-done:
		return err
	case <-time.After(spinDelay):
	}
	shown := time.Now()
	err := spinner.New().
		Title(" " + title).
		Context(ctx).
		WithOutput(os.Stderr).
		ActionWithErr(func(context.Context) error {
			err := <-done
			time.Sleep(time.Until(shown.Add(minSpin)))
			return err
		}).
		Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return context.Canceled
	}
	return err
}

package ui

import (
	"context"
	"errors"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2/spinner"
)

// The spinner queries the terminal as it starts. Skipping it for quick actions,
// and keeping it up briefly once shown, stops the replies landing on the prompt.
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

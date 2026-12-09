package ui

import (
	"context"
	"errors"
	"os"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2/spinner"
)

// Spin runs action, showing a spinner on stderr while it works when stderr
// is a terminal. Ctrl+C while the spinner is up surfaces as context.Canceled.
func Spin(ctx context.Context, title string, action func(context.Context) error) error {
	if !IsTerminal(os.Stderr) || !Styled(os.Stderr) {
		return action(ctx)
	}
	err := spinner.New().
		Title(" " + title).
		Context(ctx).
		WithOutput(os.Stderr).
		ActionWithErr(action).
		Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return context.Canceled
	}
	return err
}

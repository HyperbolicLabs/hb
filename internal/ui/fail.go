package ui

import (
	"io"

	"charm.land/lipgloss/v2"
)

// Fail writes an error, with an optional faint detail line under it.
func Fail(w io.Writer, message, detail string) {
	text := "Error: " + message
	if Styled(w) {
		text = Paint("✗", Bad) + " " + message
	}
	if detail != "" {
		text += "\n  " + Paint(detail, Muted)
	}
	_, _ = lipgloss.Fprintln(w, text)
}

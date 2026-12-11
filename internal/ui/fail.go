package ui

import (
	"io"

	"charm.land/lipgloss/v2"
)

// Fail writes an error for a person to read. Styled, it gets a red mark, and
// the detail sits under it, faint. Plain, it reads "Error: message".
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

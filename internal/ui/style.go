// Package ui holds the terminal presentation shared by hb's commands:
// colors, the table, the banner and the loading spinner.
package ui

import (
	"io"
	"os"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"
)

// Tone is the meaning a piece of text carries, which decides its color.
type Tone int

const (
	Plain Tone = iota
	Strong
	Muted
	Good
	Warn
	Bad
)

var (
	strong = lipgloss.NewStyle().Bold(true)
	muted  = lipgloss.NewStyle().Faint(true)
	cyan   = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
	// Hyperbolic purple. Print through lipgloss so terminals without 24-bit color get the nearest match.
	brand = lipgloss.NewStyle().Foreground(lipgloss.Color("#594CE9"))

	tones = map[Tone]lipgloss.Style{
		Strong: strong,
		Muted:  muted,
		Good:   lipgloss.NewStyle().Foreground(lipgloss.Green),
		Warn:   lipgloss.NewStyle().Foreground(lipgloss.Yellow),
		Bad:    lipgloss.NewStyle().Foreground(lipgloss.Red),
	}
)

// Paint renders text in the color of its tone.
func Paint(text string, tone Tone) string {
	return tones[tone].Render(text)
}

// Styled reports whether output written to w should carry colors and
// borders. It follows NO_COLOR and CLICOLOR_FORCE, and is otherwise true
// only for a terminal.
func Styled(w io.Writer) bool {
	return colorprofile.Detect(w, os.Environ()) > colorprofile.ASCII
}

// IsTerminal reports whether v is a terminal.
func IsTerminal(v any) bool {
	f, ok := v.(term.File)
	return ok && term.IsTerminal(f.Fd())
}

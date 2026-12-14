package ui

import (
	"io"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
)

// Each Braille cell holds 2 × 4 dots, which keeps the curved gaps of the Hyperbolic logo.
const logo = `⢀⣴⣿⣦          ⣴⣿⣦⡀
⢿⣿⣿⣿⣆        ⣰⣿⣿⣿⡿
 ⠙⠻⢿⣿⡄      ⢠⣿⡿⠟⠋
 ⠘⣷⣶⣤⣤⣀⣀⣀⣀⣀⣀⣤⣤⣶⣾⠇
  ⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿
 ⢠⡿⠿⠛⠛⠉⠉⠉⠉⠉⠉⠛⠛⠿⢿⡆
 ⣠⣴⣾⣿⠃      ⠘⣿⣷⣦⣄
⣾⣿⣿⣿⠏        ⠹⣿⣿⣿⣷
⠈⠻⣿⠟          ⠻⣿⠟⠁`

// Banner prints an offline quick start. Only measure the actual output terminal.
func Banner(out io.Writer, version string) error {
	var width int
	if f, ok := out.(term.File); ok && term.IsTerminal(f.Fd()) {
		width, _, _ = term.GetSize(f.Fd())
	}
	_, err := lipgloss.Fprintln(out, banner(version, width))
	return err
}

func banner(version string, width int) string {
	text := strings.Join([]string{
		strong.Render("Hyperbolic CLI") + "  " + muted.Render(version),
		"",
		"hb compute discover h100  Browse GPUs without signing in",
		"hb login                  Sign in with a browser",
		"hb account key set        Use an API key instead",
		"hb compute rent h100      Rent a machine",
		"hb compute ls             See active machines",
		"",
		"hb --help                 All commands and options",
	}, "\n")
	mark := brand.Render(logo)
	if width > 0 && lipgloss.Width(mark)+3+lipgloss.Width(text) > width {
		return "\n" + mark + "\n\n" + text + "\n"
	}
	return "\n" + lipgloss.JoinHorizontal(lipgloss.Center, mark, "   ", text) + "\n"
}

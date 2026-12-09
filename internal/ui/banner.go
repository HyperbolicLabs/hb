package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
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

// Banner is what hb prints when run with no command: the logo beside the
// name, version and a pointer to --help.
func Banner(version string) string {
	text := strings.Join([]string{
		strong.Render("Hyperbolic CLI"),
		muted.Render(version),
		"",
		"Run hb --help to see what it can do.",
	}, "\n")
	return "\n" + lipgloss.JoinHorizontal(lipgloss.Center, brand.Render(logo), "   ", text) + "\n"
}

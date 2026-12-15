package rentalcmd

import (
	"fmt"
	"io"

	"charm.land/lipgloss/v2"

	"github.com/HyperbolicLabs/hb/internal/ui"
)

// Emphasize highlights a rental ID or suggested command.
func Emphasize(text string) string {
	return ui.Paint(text, ui.Strong)
}

// PrintLine writes a line, adapting style to the output stream.
func PrintLine(w io.Writer, text string) error {
	_, err := lipgloss.Fprintln(w, text)
	return err
}

// Dollars formats a price from the API's cents.
func Dollars(cents float64) string {
	return fmt.Sprintf("$%.2f", cents/100)
}

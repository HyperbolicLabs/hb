package compute

import (
	"fmt"
	"io"

	"charm.land/lipgloss/v2"

	"github.com/HyperbolicLabs/hb/internal/ui"
)

// emphasize highlights a rental ID or suggested command.
func emphasize(text string) string {
	return ui.Paint(text, ui.Strong)
}

// printLine writes a line, adapting style to the output stream.
func printLine(w io.Writer, text string) error {
	_, err := lipgloss.Fprintln(w, text)
	return err
}

// dollars formats a price from the API's cents.
func dollars(cents float64) string {
	return fmt.Sprintf("$%.2f", cents/100)
}

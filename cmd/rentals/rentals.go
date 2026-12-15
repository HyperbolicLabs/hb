// Package rentals holds the commands that operate on GPU rentals.
package rentals

import (
	"encoding/json"
	"fmt"
	"io"

	"charm.land/lipgloss/v2"

	"github.com/HyperbolicLabs/hb/internal/ui"
)

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func em(text string) string {
	return ui.Paint(text, ui.Strong)
}

func println(w io.Writer, text string) error {
	_, err := lipgloss.Fprintln(w, text)
	return err
}

func dollars(cents float64) string {
	return fmt.Sprintf("$%.2f", cents/100)
}

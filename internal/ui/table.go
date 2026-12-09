package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
)

// Column describes one column of a table.
type Column struct {
	Header string
	Right  bool // right-align, for numbers
}

// Cell is one value in a table. A Plain cell takes its column's color.
type Cell struct {
	Text string
	Tone Tone
}

// NotApplicable is the cell for a value that does not exist for a row.
var NotApplicable = Cell{Text: "-", Tone: Muted}

// Table renders rows under columns. Styled output is colored and framed;
// plain output is bare aligned text, which suits pipes and NO_COLOR.
func Table(columns []Column, rows [][]Cell, styled bool) string {
	headers := make([]string, len(columns))
	for i, column := range columns {
		headers[i] = column.Header
	}

	t := table.New().Headers(headers...).BorderColumn(false)
	for _, row := range rows {
		text := make([]string, len(row))
		for i, cell := range row {
			text[i] = cell.Text
		}
		t.Row(text...)
	}

	if styled {
		t.Border(lipgloss.RoundedBorder()).BorderStyle(muted)
	} else {
		t.BorderTop(false).BorderBottom(false).BorderLeft(false).BorderRight(false).BorderHeader(false)
	}

	t.StyleFunc(func(row, col int) lipgloss.Style {
		style := lipgloss.NewStyle().PaddingRight(2)
		if styled {
			style = style.Padding(0, 1)
			// Alternate column colors so wide rows are easier to follow.
			if col%2 == 1 {
				style = style.Inherit(cyan)
			}
			if row == table.HeaderRow {
				style = style.Bold(true)
			} else if tone := rows[row][col].Tone; tone != Plain {
				style = tones[tone].Padding(0, 1)
			}
		}
		if columns[col].Right {
			style = style.Align(lipgloss.Right)
		}
		return style
	})

	lines := strings.Split(t.String(), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}

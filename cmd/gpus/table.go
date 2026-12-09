package gpus

import (
	"fmt"
	"strconv"

	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

func dollars(cents float64) string {
	return fmt.Sprintf("$%.2f", cents/100)
}

// countCell shows how many GPUs are free, or "yes" where the provider only
// reports that the option is in stock. It warns when one more rental would
// use them up.
func countCell(available *int, o rentaloptions.RentalOption) ui.Cell {
	if available == nil {
		return ui.Cell{Text: "yes", Tone: ui.Good}
	}
	tone := ui.Good
	if *available < o.GPUCount*2 {
		tone = ui.Warn
	}
	return ui.Cell{Text: fmt.Sprintf("%d GPUs", *available), Tone: tone}
}

func onDemandCell(o rentaloptions.RentalOption) ui.Cell {
	switch {
	case o.SpotOnly:
		return ui.NotApplicable
	case !o.Enabled:
		return ui.Cell{Text: "no", Tone: ui.Bad}
	default:
		return countCell(o.TotalAvailable, o)
	}
}

func spotCell(o rentaloptions.RentalOption) ui.Cell {
	switch {
	case o.SupportsSpot:
		return countCell(o.SpotAvailable, o)
	case o.SpotAvailable != nil:
		// The API reports spot capacity to callers who cannot rent it; show it, but not as available to them.
		return ui.Cell{Text: fmt.Sprintf("%d GPUs", *o.SpotAvailable), Tone: ui.Muted}
	default:
		return ui.NotApplicable
	}
}

// spotPriceCell shows the hourly spot price divided by per, for options the caller can rent on spot.
func spotPriceCell(o rentaloptions.RentalOption, per int) ui.Cell {
	if !o.SupportsSpot || o.SpotCostPerHourCents == nil {
		return ui.NotApplicable
	}
	return ui.Cell{Text: dollars(*o.SpotCostPerHourCents / float64(per))}
}

func onDemandPriceCell(o rentaloptions.RentalOption, per int) ui.Cell {
	if o.SpotOnly {
		return ui.NotApplicable
	}
	return ui.Cell{Text: dollars(o.CostPerHourCents / float64(per))}
}

func noticeCell(o rentaloptions.RentalOption) ui.Cell {
	switch seconds := o.SpotNoticeSeconds; {
	case seconds == nil:
		return ui.NotApplicable
	case *seconds%60 == 0:
		return ui.Cell{Text: fmt.Sprintf("%d min", *seconds/60)}
	default:
		return ui.Cell{Text: fmt.Sprintf("%ds", *seconds)}
	}
}

// commonCells are the columns every rental-option table starts with.
func commonCells(o rentaloptions.RentalOption) []ui.Cell {
	return []ui.Cell{
		{Text: o.GPUType, Tone: ui.Strong},
		{Text: strconv.Itoa(o.GPUCount)},
		{Text: o.Region},
		{Text: o.MachineType},
	}
}

var commonColumns = []ui.Column{{Header: "GPU"}, {Header: "COUNT", Right: true}, {Header: "REGION"}, {Header: "MACHINE"}}

func gpusTable(options []rentaloptions.RentalOption, styled bool) string {
	columns := append(commonColumns[:len(commonColumns):len(commonColumns)],
		ui.Column{Header: "$/HR", Right: true},
		ui.Column{Header: "$/GPU/HR", Right: true},
		ui.Column{Header: "ON-DEMAND"},
		ui.Column{Header: "SPOT $/HR", Right: true},
		ui.Column{Header: "SPOT"},
	)
	rows := make([][]ui.Cell, len(options))
	for i, o := range options {
		rows[i] = append(commonCells(o),
			onDemandPriceCell(o, 1),
			onDemandPriceCell(o, o.GPUCount),
			onDemandCell(o),
			spotPriceCell(o, 1),
			spotCell(o),
		)
	}
	return ui.Table(columns, rows, styled)
}

func spotTable(options []rentaloptions.RentalOption, styled bool) string {
	columns := append(commonColumns[:len(commonColumns):len(commonColumns)],
		ui.Column{Header: "SPOT $/HR", Right: true},
		ui.Column{Header: "$/GPU/HR", Right: true},
		ui.Column{Header: "SPOT"},
		ui.Column{Header: "NOTICE", Right: true},
	)
	rows := make([][]ui.Cell, len(options))
	for i, o := range options {
		rows[i] = append(commonCells(o),
			spotPriceCell(o, 1),
			spotPriceCell(o, o.GPUCount),
			spotCell(o),
			noticeCell(o),
		)
	}
	return ui.Table(columns, rows, styled)
}

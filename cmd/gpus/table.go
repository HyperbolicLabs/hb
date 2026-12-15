package gpus

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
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

type gpuLocation struct {
	gpu, region, machine string
}

type largestRentals struct {
	onDemand, spot *rentaloptions.RentalOption
	hasOnDemand    bool
}

func rentableOnDemand(o rentaloptions.RentalOption) bool {
	return o.Enabled && !o.SpotOnly && (o.TotalAvailable == nil || *o.TotalAvailable >= o.GPUCount)
}

func rentableOnSpot(o rentaloptions.RentalOption) bool {
	return o.Enabled && o.SupportsSpot && o.SpotCostPerHourCents != nil && o.HasSpotCapacity()
}

func largestByLocation(options []rentaloptions.RentalOption) map[gpuLocation]largestRentals {
	groups := make(map[gpuLocation]largestRentals)
	for i := range options {
		o := &options[i]
		key := gpuLocation{o.GPUType, o.Region, o.MachineType}
		group := groups[key]
		if !o.SpotOnly {
			group.hasOnDemand = true
			if rentableOnDemand(*o) &&
				(group.onDemand == nil || o.GPUCount > group.onDemand.GPUCount ||
					o.GPUCount == group.onDemand.GPUCount && o.CostPerHourCents < group.onDemand.CostPerHourCents) {
				group.onDemand = o
			}
		}
		if rentableOnSpot(*o) && (group.spot == nil || o.GPUCount > group.spot.GPUCount ||
			o.GPUCount == group.spot.GPUCount && *o.SpotCostPerHourCents < *group.spot.SpotCostPerHourCents) {
			group.spot = o
		}
		groups[key] = group
	}
	return groups
}

func rentalSizeCell(o *rentaloptions.RentalOption) ui.Cell {
	text := fmt.Sprintf("%d GPUs", o.GPUCount)
	if o.GPUCount == 1 {
		text = "1 GPU"
	}
	switch nodes := o.NodeCount(); {
	case nodes == 1:
		text += " (1 node)"
	case nodes > 1:
		text += fmt.Sprintf(" (%d nodes)", nodes)
	}
	return ui.Cell{Text: text, Tone: ui.Good}
}

func gpusTable(options []rentaloptions.RentalOption, styled bool) string {
	columns := []ui.Column{
		{Header: "GPU"}, {Header: "REGION"}, {Header: "MACHINE"},
		{Header: "ON-DEMAND MAX"}, {Header: "ON-DEMAND $/GPU/HR", Right: true},
		{Header: "SPOT MAX"}, {Header: "SPOT $/GPU/HR", Right: true},
	}
	groups := largestByLocation(options)
	keys := slices.SortedFunc(maps.Keys(groups), func(a, b gpuLocation) int {
		return cmp.Or(cmp.Compare(a.gpu, b.gpu), cmp.Compare(a.region, b.region), cmp.Compare(a.machine, b.machine))
	})
	rows := make([][]ui.Cell, 0, len(keys))
	for _, key := range keys {
		group := groups[key]
		onDemand, onDemandPrice, spot, spotPrice := ui.NotApplicable, ui.NotApplicable, ui.NotApplicable, ui.NotApplicable
		if o := group.onDemand; o != nil {
			onDemand = rentalSizeCell(o)
			onDemandPrice = ui.Cell{Text: dollars(o.CostPerHourCents / float64(o.GPUCount))}
		} else if group.hasOnDemand {
			onDemand = ui.Cell{Text: "no", Tone: ui.Bad}
		}
		if o := group.spot; o != nil {
			spot = rentalSizeCell(o)
			spotPrice = spotPriceCell(*o, o.GPUCount)
		}
		rows = append(rows, []ui.Cell{
			{Text: key.gpu, Tone: ui.Strong}, {Text: key.region}, {Text: key.machine},
			onDemand, onDemandPrice, spot, spotPrice,
		})
	}
	return ui.Table(columns, rows, styled)
}

func displayMachineType(machine string) string {
	if machine == "virtual-machine" {
		return "vm"
	}
	return machine
}

func exactGpusTable(options []rentaloptions.RentalOption, styled bool) string {
	columns := []ui.Column{
		{Header: "GPU"}, {Header: "COUNT", Right: true}, {Header: "TYPE"}, {Header: "REGION"},
		{Header: "ON-DEMAND/HR", Right: true}, {Header: "SPOT/HR", Right: true}, {Header: "SPOT NOTICE", Right: true},
	}
	rows := make([][]ui.Cell, 0, len(options))
	for _, o := range options {
		onDemand, spot, notice := ui.NotApplicable, ui.NotApplicable, ui.NotApplicable
		onDemandRentable, spotRentable := rentableOnDemand(o), rentableOnSpot(o)
		if !onDemandRentable && !spotRentable {
			continue
		}
		if onDemandRentable {
			onDemand = ui.Cell{Text: dollars(o.CostPerHourCents)}
		}
		if spotRentable {
			spot = spotPriceCell(o, 1)
			notice = noticeCell(o)
		}
		rows = append(rows, []ui.Cell{
			{Text: o.GPUType, Tone: ui.Strong}, {Text: strconv.Itoa(o.GPUCount)},
			{Text: displayMachineType(o.MachineType)}, {Text: o.Region}, onDemand, spot, notice,
		})
	}
	if len(rows) == 0 {
		return ""
	}
	return ui.Table(columns, rows, styled)
}

func spotTable(options []rentaloptions.RentalOption, styled bool) string {
	columns := []ui.Column{
		{Header: "GPU"}, {Header: "COUNT", Right: true}, {Header: "REGION"}, {Header: "MACHINE"},
		{Header: "SPOT $/HR", Right: true}, {Header: "$/GPU/HR", Right: true},
		{Header: "SPOT"}, {Header: "NOTICE", Right: true},
	}
	rows := make([][]ui.Cell, len(options))
	for i, o := range options {
		rows[i] = []ui.Cell{
			{Text: o.GPUType, Tone: ui.Strong},
			{Text: strconv.Itoa(o.GPUCount)},
			{Text: o.Region},
			{Text: o.MachineType},
			spotPriceCell(o, 1),
			spotPriceCell(o, o.GPUCount),
			spotCell(o),
			noticeCell(o),
		}
	}
	return ui.Table(columns, rows, styled)
}

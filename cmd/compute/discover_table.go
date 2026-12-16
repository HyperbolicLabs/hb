package compute

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/HyperbolicLabs/hb/internal/rentaloptions"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

func discoverDollars(cents float64) string {
	return fmt.Sprintf("$%.2f", cents/100)
}

// discoverCountCell shows how many GPUs are free, or "yes" where the provider only
// reports that the option is in stock. It warns when one more machine would
// use them up.
func discoverCountCell(available *int, o rentaloptions.RentalOption) ui.Cell {
	if available == nil {
		return ui.Cell{Text: "yes", Tone: ui.Good}
	}
	tone := ui.Good
	if *available < o.GPUCount*2 {
		tone = ui.Warn
	}
	return ui.Cell{Text: fmt.Sprintf("%d GPUs", *available), Tone: tone}
}

// discoverSpotPriceCell shows the hourly spot price divided by per, for options the caller can rent on spot.
func discoverSpotPriceCell(o rentaloptions.RentalOption, per int) ui.Cell {
	if !o.SupportsSpot || o.SpotCostPerHourCents == nil {
		return ui.NotApplicable
	}
	return ui.Cell{Text: discoverDollars(*o.SpotCostPerHourCents / float64(per))}
}

func discoverNoticeCell(o rentaloptions.RentalOption) ui.Cell {
	switch seconds := o.SpotNoticeSeconds; {
	case seconds == nil:
		return ui.NotApplicable
	case *seconds%60 == 0:
		return ui.Cell{Text: fmt.Sprintf("%d min", *seconds/60)}
	default:
		return ui.Cell{Text: fmt.Sprintf("%ds", *seconds)}
	}
}

type discoverLocation struct {
	gpu, region, machine string
}

type largestDiscoverOptions struct {
	onDemand, spot *rentaloptions.RentalOption
	hasOnDemand    bool
}

func discoverRentableOnDemand(o rentaloptions.RentalOption) bool {
	return o.Enabled && !o.SpotOnly && (o.TotalAvailable == nil || *o.TotalAvailable >= o.GPUCount)
}

func discoverRentableOnSpot(o rentaloptions.RentalOption) bool {
	return o.Enabled && o.SupportsSpot && o.SpotCostPerHourCents != nil && o.HasSpotCapacity()
}

func largestDiscoverOptionsByLocation(options []rentaloptions.RentalOption) map[discoverLocation]largestDiscoverOptions {
	groups := make(map[discoverLocation]largestDiscoverOptions)
	for i := range options {
		o := &options[i]
		key := discoverLocation{o.GPUType, o.Region, o.MachineType}
		group := groups[key]
		if !o.SpotOnly {
			group.hasOnDemand = true
			if discoverRentableOnDemand(*o) &&
				(group.onDemand == nil || o.GPUCount > group.onDemand.GPUCount ||
					o.GPUCount == group.onDemand.GPUCount && o.CostPerHourCents < group.onDemand.CostPerHourCents) {
				group.onDemand = o
			}
		}
		if discoverRentableOnSpot(*o) && (group.spot == nil || o.GPUCount > group.spot.GPUCount ||
			o.GPUCount == group.spot.GPUCount && *o.SpotCostPerHourCents < *group.spot.SpotCostPerHourCents) {
			group.spot = o
		}
		groups[key] = group
	}
	return groups
}

func discoverSizeCell(o *rentaloptions.RentalOption) ui.Cell {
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

func discoverOverviewTable(options []rentaloptions.RentalOption, styled bool) string {
	columns := []ui.Column{
		{Header: "GPU"}, {Header: "REGION"}, {Header: "MACHINE"},
		{Header: "ON-DEMAND MAX"}, {Header: "ON-DEMAND $/GPU/HR", Right: true},
		{Header: "SPOT MAX"}, {Header: "SPOT $/GPU/HR", Right: true},
	}
	groups := largestDiscoverOptionsByLocation(options)
	keys := slices.SortedFunc(maps.Keys(groups), func(a, b discoverLocation) int {
		return cmp.Or(cmp.Compare(a.gpu, b.gpu), cmp.Compare(a.region, b.region), cmp.Compare(a.machine, b.machine))
	})
	rows := make([][]ui.Cell, 0, len(keys))
	for _, key := range keys {
		group := groups[key]
		onDemand, onDemandPrice, spot, spotPrice := ui.NotApplicable, ui.NotApplicable, ui.NotApplicable, ui.NotApplicable
		if o := group.onDemand; o != nil {
			onDemand = discoverSizeCell(o)
			onDemandPrice = ui.Cell{Text: discoverDollars(o.CostPerHourCents / float64(o.GPUCount))}
		} else if group.hasOnDemand {
			onDemand = ui.Cell{Text: "no", Tone: ui.Bad}
		}
		if o := group.spot; o != nil {
			spot = discoverSizeCell(o)
			spotPrice = discoverSpotPriceCell(*o, o.GPUCount)
		}
		rows = append(rows, []ui.Cell{
			{Text: key.gpu, Tone: ui.Strong}, {Text: key.region}, {Text: key.machine},
			onDemand, onDemandPrice, spot, spotPrice,
		})
	}
	return ui.Table(columns, rows, styled)
}

func discoverMachineType(machine string) string {
	if machine == "virtual-machine" {
		return "vm"
	}
	return machine
}

func discoverExactCountTable(options []rentaloptions.RentalOption, styled bool) string {
	columns := []ui.Column{
		{Header: "GPU"}, {Header: "COUNT", Right: true}, {Header: "TYPE"}, {Header: "REGION"},
		{Header: "ON-DEMAND/HR", Right: true}, {Header: "SPOT/HR", Right: true}, {Header: "SPOT NOTICE", Right: true},
	}
	rows := make([][]ui.Cell, 0, len(options))
	for _, o := range options {
		onDemand, spot, notice := ui.NotApplicable, ui.NotApplicable, ui.NotApplicable
		onDemandRentable, spotRentable := discoverRentableOnDemand(o), discoverRentableOnSpot(o)
		if !onDemandRentable && !spotRentable {
			continue
		}
		if onDemandRentable {
			onDemand = ui.Cell{Text: discoverDollars(o.CostPerHourCents)}
		}
		if spotRentable {
			spot = discoverSpotPriceCell(o, 1)
			notice = discoverNoticeCell(o)
		}
		rows = append(rows, []ui.Cell{
			{Text: o.GPUType, Tone: ui.Strong}, {Text: strconv.Itoa(o.GPUCount)},
			{Text: discoverMachineType(o.MachineType)}, {Text: o.Region}, onDemand, spot, notice,
		})
	}
	if len(rows) == 0 {
		return ""
	}
	return ui.Table(columns, rows, styled)
}

func discoverSpotTable(options []rentaloptions.RentalOption, styled bool) string {
	columns := []ui.Column{
		{Header: "GPU"}, {Header: "COUNT", Right: true}, {Header: "TYPE"}, {Header: "REGION"},
		{Header: "SPOT/HR", Right: true}, {Header: "CAPACITY"}, {Header: "ACCESS"}, {Header: "NOTICE", Right: true},
	}
	rows := make([][]ui.Cell, len(options))
	for i, o := range options {
		capacity := discoverCountCell(o.SpotAvailable, o)
		price, access := ui.NotApplicable, ui.Cell{Text: "reported only", Tone: ui.Muted}
		if discoverRentableOnSpot(o) {
			price = discoverSpotPriceCell(o, 1)
			access = ui.Cell{Text: "rentable", Tone: ui.Good}
		} else {
			capacity.Tone = ui.Muted
		}
		rows[i] = []ui.Cell{
			{Text: o.GPUType, Tone: ui.Strong}, {Text: strconv.Itoa(o.GPUCount)},
			{Text: discoverMachineType(o.MachineType)}, {Text: o.Region},
			price, capacity, access, discoverNoticeCell(o),
		}
	}
	return ui.Table(columns, rows, styled)
}

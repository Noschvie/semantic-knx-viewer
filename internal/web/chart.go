// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"fmt"
	"strconv"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
)

type chartKind int

const (
	hourlyKind chartKind = iota
	dailyKind
)

const (
	// Bars are drawn in a 10-unit slot each, 8 units wide, on a viewBox that
	// is stretched to the box (preserveAspectRatio="none"), so the SVG needs
	// no script and no size from the server.
	slotWidth = 10
	barWidth  = 8
	plotTop   = 100
	// minBarHeight keeps a small non-zero count visible next to a large one.
	minBarHeight = 1.5
)

// ChartView is a bar chart prepared for the template: SVG bars, axis labels
// and the same values as a table (K7).
type ChartView struct {
	ID          string
	Kind        chartKind
	ViewBox     string
	AxisEnd     int
	MaxLabel    string
	Bars        []BarView
	Labels      []LabelView
	Rows        []RowView
	Summary     string
	Approximate bool
	// HasNoData tells whether the legend needs the "No data" entry.
	HasNoData bool
	HasPart   bool
	PeriodCol string
}

// BarView is one rectangle of the SVG.
type BarView struct {
	Class      string
	X, Y, H, W string
	Title      string
}

// LabelView is one slot of the x axis; Text is empty for slots without label.
type LabelView struct {
	Text string
	// Late slots right-align their label so it stays inside the chart.
	Late bool
}

// RowView is one row of the table.
type RowView struct {
	Period string
	Count  string
	// Note is "partial" or "no data" as text.
	Note string
}

func newChartView(id string, kind chartKind, chart dashboard.Chart, loc *time.Location) ChartView {
	n := len(chart.Bars)
	v := ChartView{
		ID: id, Kind: kind, ViewBox: fmt.Sprintf("0 0 %d %d", n*slotWidth, plotTop),
		AxisEnd: n * slotWidth, Approximate: chart.Approximate,
	}
	// Also "0" for a chart without events, so the axis is still labelled.
	v.MaxLabel = number(chart.Max)
	v.PeriodCol = "Hour"
	if kind == dailyKind {
		v.PeriodCol = "Day"
	}

	for i, bar := range chart.Bars {
		period := barPeriod(kind, bar, loc)
		view := BarView{Class: "bar", X: strconv.Itoa(i*slotWidth + (slotWidth-barWidth)/2), W: strconv.Itoa(barWidth)}
		row := RowView{Period: period, Count: number(bar.Count)}
		var what string
		switch {
		case bar.NoData:
			view.Class += " nodata"
			view.Y, view.H = "0", strconv.Itoa(plotTop)
			row.Count, row.Note = "–", "no data"
			what = "no data"
			v.HasNoData = true
			// Today stays marked as running, also without stored events.
			if bar.Partial {
				view.Class += " partial"
				row.Note = "no data, partial"
				what += ", still running"
				v.HasPart = true
			}
		default:
			height := 0.0
			if chart.Max > 0 {
				height = float64(bar.Count) * plotTop / float64(chart.Max)
				if bar.Count > 0 {
					height = max(height, minBarHeight)
				}
			}
			view.Y = strconv.FormatFloat(plotTop-height, 'f', 1, 64)
			view.H = strconv.FormatFloat(height, 'f', 1, 64)
			what = plural(bar.Count, "event")
			if bar.Partial {
				view.Class += " partial"
				row.Note = "partial"
				what += ", still running"
				v.HasPart = true
			}
		}
		view.Title = period + ": " + what
		v.Bars = append(v.Bars, view)
		v.Rows = append(v.Rows, row)
		v.Labels = append(v.Labels, label(kind, i, n, bar, loc))
	}
	v.Summary = summary(kind, chart)
	return v
}

func barPeriod(kind chartKind, bar dashboard.Bar, loc *time.Location) string {
	start := bar.Start.In(loc)
	if kind == dailyKind {
		return start.Format("Mon 2 Jan 2006")
	}
	return start.Format("Mon 2 Jan 15:04 MST") + "–" + bar.End.In(loc).Format("15:04 MST")
}

// label places a few labels: the local midnight, 06:00, 12:00 and 18:00 on
// the hourly chart and every seventh day on the daily one. The labels of the
// last slots are right-aligned.
func label(kind chartKind, i, n int, bar dashboard.Bar, loc *time.Location) LabelView {
	start := bar.Start.In(loc)
	out := LabelView{Late: i >= n-3}
	switch {
	case kind == hourlyKind && start.Hour()/6 != start.Add(-time.Hour).Hour()/6:
		out.Text = start.Format("15:04")
	case kind == dailyKind && i%7 == 0:
		out.Text = start.Format("Jan 2")
	}
	return out
}

func summary(kind chartKind, chart dashboard.Chart) string {
	if kind == hourlyKind {
		return fmt.Sprintf("Events per hour over the last 24 hours: %s in total, at most %s in one hour. The last bar is the current hour and still running.",
			plural(chart.Total, "event"), plural(chart.Max, "event"))
	}
	text := fmt.Sprintf("Events per day over the last 31 days: %s in total, at most %s on one day. The last bar is today and still running.",
		plural(chart.Total, "event"), plural(chart.Max, "event"))
	if chart.Approximate {
		text += " The day limits are approximate."
	}
	return text
}

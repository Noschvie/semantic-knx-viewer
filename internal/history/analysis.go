// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package history

import (
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
)

// Summary counts what a reader of the events has to be told.
type Summary struct {
	// Total is the number of events.
	Total int
	// Imported events have no DPT at capture.
	Imported int
	// Unknown events are not imported but carry no DPT at capture.
	Unknown int
	// Changed events were captured under another DPT than the current one.
	Changed int
	// Null events have no value.
	Null int
}

// Point is one event of a chart.
type Point struct {
	Time time.Time
	// Value is the number, or 0 or 1 for a binary type.
	Value float64
}

// Slice is the events of one of the ChartSlices equal parts of the range.
type Slice struct {
	// Index counts from the start of the range.
	Index int
	// Min and Max are the extremes of the values of the slice, Last the value
	// of its latest event.
	Min, Max, Last float64
	Count          int
}

// Plot is the data of a chart: the events as points of one numeric or binary
// DPT. The gateway's events are never interpolated.
//
// Up to MaxChartEvents events every event is a point. A longer history is
// reduced to Slices (spec 3.6): the page must say so, and the table keeps
// every event.
type Plot struct {
	Kind datapoints.Kind
	// Count is the number of events the chart shows.
	Count  int
	Points []Point
	// Reduced means Slices stand for the events instead of Points.
	Reduced bool
	Slices  []Slice
	// Min and Max are the extremes of all values.
	Min, Max float64
	// Unit is the unit of a numeric DPT, "" for a binary one.
	Unit string
	// Off and On name the two states of a binary DPT.
	Off, On string
	// Uncertain counts the events whose DPT at capture is not known
	// (imported events, or none delivered): the chart reads them with the
	// current DPT, which is a guess the page must say (spec 3.6).
	Uncertain int
}

const (
	// MaxChartEvents is the most events a chart draws one by one.
	MaxChartEvents = 2000
	// ChartSlices is the parts of the range a longer history is reduced to.
	ChartSlices = 500
)

// NoChart is the reason there is no chart of a history; ChartOK, the empty
// one, means there is a chart. The table stays complete for all of them.
type NoChart string

// Reasons for no chart.
const (
	ChartOK        NoChart = ""
	NoChartType    NoChart = "This type of value has no chart."
	NoChartChanged NoChart = "The DPT of the datapoint changed within this range, so the values cannot be drawn on one scale."
	NoChartNull    NoChart = "Some events have no value."
	NoChartInvalid NoChart = "Some values are not valid for the DPT."
	NoChartEmpty   NoChart = "There are no events."
)

// Analysis is what a reader needs to know about a history, found once per
// read and not per page view.
type Analysis struct {
	Summary Summary
	// Plot is the chart; NoChart says why there is none.
	Plot    Plot
	NoChart NoChart
}

// Analyze counts the events against dpt, the DPT of the datapoint now, and
// draws them as one chart over [start, end) if they allow it: a chart is only
// made for a known numeric or binary DPT, for events that all have a valid
// value and none under another DPT. Mixed or unreadable values go to the
// table.
func Analyze(events *Series, dpt string, start, end time.Time) Analysis {
	a := Analysis{Summary: Summary{Total: events.Len()}}
	kind := datapoints.KindOf(dpt)
	switch {
	case kind == datapoints.KindOther:
		a.NoChart = NoChartType
	case events.Len() == 0:
		a.NoChart = NoChartEmpty
	}
	plot := Plot{Kind: kind}
	if kind == datapoints.KindNumeric {
		plot.Unit = datapoints.Unit(dpt)
	} else if kind == datapoints.KindBinary {
		plot.Off, plot.On = datapoints.BinaryLabels(dpt)
	}
	draw := a.NoChart == ChartOK
	if draw {
		plot.Points = make([]Point, 0, min(events.Len(), MaxChartEvents))
	}
	slices := make([]Slice, ChartSlices)
	span := float64(end.Sub(start))

	for i := 0; i < events.Len(); i++ {
		e := events.At(i)
		switch {
		case e.Imported:
			a.Summary.Imported++
		case e.DPTAtCapture == "":
			a.Summary.Unknown++
		case dpt != "" && e.DPTAtCapture != dpt:
			a.Summary.Changed++
		}
		shown := datapoints.DisplayValue(e.Value, e.ValueType, "", "")
		if !shown.Present {
			a.Summary.Null++
		}
		if !draw {
			continue
		}

		var v float64
		switch {
		case e.DPTAtCapture != "" && e.DPTAtCapture != dpt && !e.Imported:
			a.NoChart = NoChartChanged
		case !shown.Present:
			a.NoChart = NoChartNull
		case kind == datapoints.KindNumeric:
			n, ok := datapoints.ParseNumber(dpt, shown.Original)
			if !ok {
				a.NoChart = NoChartInvalid
			}
			v = n
		default:
			on, ok := datapoints.ParseBinary(shown.Original)
			if !ok {
				a.NoChart = NoChartInvalid
			}
			if on {
				v = 1
			}
		}
		if a.NoChart != ChartOK {
			draw, plot.Points, slices = false, nil, nil
			continue
		}

		if e.Imported || e.DPTAtCapture == "" {
			plot.Uncertain++
		}
		if plot.Count == 0 || v < plot.Min {
			plot.Min = v
		}
		if plot.Count == 0 || v > plot.Max {
			plot.Max = v
		}
		plot.Count++
		if plot.Points != nil {
			if len(plot.Points) < MaxChartEvents {
				plot.Points = append(plot.Points, Point{Time: e.Time, Value: v})
			} else {
				plot.Points = nil
			}
		}
		s := &slices[sliceOf(e.Time.Sub(start), span)]
		if s.Count == 0 || v < s.Min {
			s.Min = v
		}
		if s.Count == 0 || v > s.Max {
			s.Max = v
		}
		s.Last = v
		s.Count++
	}

	if a.NoChart == ChartOK {
		if plot.Points == nil {
			plot.Reduced = true
			for i, s := range slices {
				if s.Count > 0 {
					s.Index = i
					plot.Slices = append(plot.Slices, s)
				}
			}
		}
		a.Plot = plot
	}
	return a
}

// sliceOf is the slice an event belongs to, d after the start of a range of
// length span. Events outside the range (a gateway that does not filter) go
// to the first or the last.
func sliceOf(d time.Duration, span float64) int {
	if span <= 0 {
		return 0
	}
	return min(max(int(float64(d)/span*ChartSlices), 0), ChartSlices-1)
}

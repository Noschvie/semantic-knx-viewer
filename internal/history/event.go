// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package history reads the stored events of one datapoint from the
// gateway's history-events endpoint (spec 4.2) and prepares them for the
// detail page: the complete traversal of all pages with a cache shared by all
// sessions, the reading of each event under its own DPT, and the points of a
// chart (spec 3.6).
package history

import (
	"encoding/json"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

const maxTextRunes = 200

// Event is one stored event as the gateway delivers it. The value keeps the
// stored type; it is never reinterpreted with the current DPT.
type Event struct {
	// ID is the stable event ID.
	ID   string
	Time time.Time
	// Value is the raw JSON of attributes.value; null or missing without one.
	Value     json.RawMessage
	ValueType string
	// DPTAtCapture is the DPT stored with the event; "" if the gateway has
	// none (always for imported events).
	DPTAtCapture string
	// GA is the group address the event was telegrammed on.
	GA string
	// Imported marks events imported from knx-lens: their stored DPT need not
	// be the one of the recording.
	Imported bool
}

// decodeEvent reads a history-event resource. An event without a readable
// timestamp cannot be placed in the history, so it fails the traversal: the
// answer does not keep the contract and must not look complete.
func decodeEvent(r gateway.Resource) (Event, error) {
	var attrs, meta map[string]json.RawMessage
	_ = json.Unmarshal(r.Attributes, &attrs)
	_ = json.Unmarshal(r.Meta, &meta)

	e := Event{
		ID:           r.ID,
		Value:        attrs["value"],
		ValueType:    datapoints.CleanText(str(attrs["valueType"]), maxTextRunes),
		DPTAtCapture: datapoints.CleanText(str(attrs["dptAtCapture"]), maxTextRunes),
		GA:           datapoints.CleanText(str(meta["ga"]), maxTextRunes),
	}
	_ = json.Unmarshal(meta["imported"], &e.Imported)
	ts, err := time.Parse(time.RFC3339Nano, str(attrs["timestamp"]))
	if err != nil {
		return Event{}, &gateway.Error{Kind: gateway.KindInvalid}
	}
	e.Time = ts
	return e, nil
}

func str(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// Reading is an event read under the DPT of its datapoint.
type Reading struct {
	Event
	// Value is how the value is shown; not Present for a null value, which is
	// neither 0 nor an error.
	Value datapoints.Display
	// Changed means the event was captured under another DPT than the
	// datapoint has now. Its value is shown as received.
	Changed bool
	// Uncertain means the DPT at capture is not known (imported event, or
	// the gateway sent none), so reading the value under the current DPT is a
	// guess (spec 3.6).
	Uncertain bool
}

// Read interprets e under dpt, the DPT of the datapoint now. The value of a
// changed DPT and of an imported event stays as received.
func Read(e Event, dpt string) Reading {
	r := Reading{Event: e}
	switch {
	case e.Imported:
		r.Uncertain = true
		r.Value = datapoints.DisplayValue(e.Value, e.ValueType, "", "")
	case e.DPTAtCapture != "" && dpt != "" && e.DPTAtCapture != dpt:
		r.Changed = true
		r.Value = datapoints.DisplayValue(e.Value, e.ValueType, dpt, e.DPTAtCapture)
	default:
		r.Value = datapoints.DisplayValue(e.Value, e.ValueType, dpt, e.DPTAtCapture)
		// Only a reading that applied the DPT depends on it being right.
		r.Uncertain = e.DPTAtCapture == "" && r.Value.Interpreted
	}
	return r
}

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

// Summarize counts the events against the DPT of the datapoint.
func Summarize(events []Event, dpt string) Summary {
	s := Summary{Total: len(events)}
	for _, e := range events {
		switch {
		case e.Imported:
			s.Imported++
		case e.DPTAtCapture == "":
			s.Unknown++
		case dpt != "" && e.DPTAtCapture != dpt:
			s.Changed++
		}
		if !datapoints.DisplayValue(e.Value, e.ValueType, "", "").Present {
			s.Null++
		}
	}
	return s
}

// Point is one event of a chart.
type Point struct {
	Time time.Time
	// Value is the number, or 0 or 1 for a binary type.
	Value float64
}

// Plot is the data of a chart: the events as points of one numeric or binary
// DPT. The gateway's events are never interpolated or aggregated.
type Plot struct {
	Kind   datapoints.Kind
	Points []Point
	// Min and Max are the extremes of the values.
	Min, Max float64
	// Unit is the unit of a numeric DPT, "" for a binary one.
	Unit string
	// Off and On name the two states of a binary DPT.
	Off, On string
	// Uncertain counts the points whose DPT at capture is not known
	// (imported events, or none delivered): the chart reads them with the
	// current DPT, which is a guess the page must say (spec 3.6).
	Uncertain int
}

// MaxChartEvents bounds the events a chart draws. A chart of more would need
// a reduction, which is not done: the table lists every event.
const MaxChartEvents = 2000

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
	NoChartTooMany NoChart = "There are too many events for a chart."
	NoChartEmpty   NoChart = "There are no events."
)

// NewPlot draws the events of a datapoint with the DPT dpt, or says why it
// cannot: a chart is only made for a known numeric or binary DPT, for events
// that all have a valid value and none under another DPT. Mixed or
// unreadable values go to the table.
func NewPlot(events []Event, dpt string) (Plot, NoChart) {
	kind := datapoints.KindOf(dpt)
	switch {
	case kind == datapoints.KindOther:
		return Plot{}, NoChartType
	case len(events) == 0:
		return Plot{}, NoChartEmpty
	case len(events) > MaxChartEvents:
		return Plot{}, NoChartTooMany
	}
	p := Plot{Kind: kind, Points: make([]Point, 0, len(events))}
	if kind == datapoints.KindNumeric {
		p.Unit = datapoints.Unit(dpt)
	} else {
		p.Off, p.On = datapoints.BinaryLabels(dpt)
	}
	for i, e := range events {
		if e.DPTAtCapture != "" && e.DPTAtCapture != dpt && !e.Imported {
			return Plot{}, NoChartChanged
		}
		if e.Imported || e.DPTAtCapture == "" {
			p.Uncertain++
		}
		shown := datapoints.DisplayValue(e.Value, e.ValueType, "", "")
		if !shown.Present {
			return Plot{}, NoChartNull
		}
		var v float64
		if kind == datapoints.KindNumeric {
			n, ok := datapoints.ParseNumber(dpt, shown.Original)
			if !ok {
				return Plot{}, NoChartInvalid
			}
			v = n
		} else {
			on, ok := datapoints.ParseBinary(shown.Original)
			if !ok {
				return Plot{}, NoChartInvalid
			}
			if on {
				v = 1
			}
		}
		if i == 0 || v < p.Min {
			p.Min = v
		}
		if i == 0 || v > p.Max {
			p.Max = v
		}
		p.Points = append(p.Points, Point{Time: e.Time, Value: v})
	}
	return p, ChartOK
}

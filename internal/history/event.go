// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package history reads the stored events of one datapoint from the
// gateway's history-events endpoint (spec 4.2) and prepares them for the
// detail page: the complete traversal of all pages of a range with a cache
// shared by all sessions, the reading of each event under its own DPT, and
// the points of a chart (spec 3.6).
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
	// ID is the stable event ID. A Series does not keep it.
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

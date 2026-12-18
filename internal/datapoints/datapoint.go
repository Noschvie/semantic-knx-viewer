// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package datapoints reads the datapoint set of the gateway for the list and
// detail pages: the full scan of all pages with a cache shared by all
// sessions, the substring search, paging and the display of values (spec
// 3.4, 3.5, 3.6).
package datapoints

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

const (
	maxTextRunes  = 200
	maxValueRunes = 1000
)

// Datapoint is one datapoint as the gateway lists it. Every member is
// optional on the wire, so the zero value of a field means "not delivered".
type Datapoint struct {
	// ID is the public resource ID; list and detail use the same one (K2).
	ID string
	// Title is attributes.title.
	Title string
	// GA is the readable group address (meta.ga).
	GA string
	// DPT is the datapoint type of the mapping (meta.dpt), e.g. "9.001".
	DPT string
	// DPTAtCapture is the DPT the value was captured with (meta.knx:dptAtCapture).
	DPTAtCapture string
	// DatapointID is the gateway's internal ID (meta.datapointId).
	DatapointID string
	// Types is attributes.datapointType.
	Types     []string
	ValueType string
	// Readable and Writable are API properties; nil if not delivered.
	Readable *bool
	Writable *bool
	// HasState is meta.hasCurrentState; without it there is no current value.
	HasState bool
	// Value is the raw JSON of attributes.value.
	Value json.RawMessage
	// Timestamp is the time of the value; zero if there is none.
	Timestamp time.Time

	// Lower-case fields of the search.
	nameLower, gaLower, dptLower, idLower string
}

// Name is what the pages call the datapoint: the title, else the technical
// ID (spec 3.4).
func (d Datapoint) Name() string {
	switch {
	case d.Title != "":
		return d.Title
	case d.DatapointID != "":
		return d.DatapointID
	}
	return d.ID
}

// HasValue reports whether there is a current value to show. A missing state
// is not a value, and null is not 0.
func (d Datapoint) HasValue() bool { return d.HasState && !isNull(d.Value) }

func isNull(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) == 0 || string(raw) == "null"
}

// decode reads a datapoint resource. It tolerates members of an unexpected
// type by leaving them empty: one odd datapoint must not make the whole list
// unreadable.
func decode(r gateway.Resource) Datapoint {
	var attrs, meta map[string]json.RawMessage
	_ = json.Unmarshal(r.Attributes, &attrs)
	_ = json.Unmarshal(r.Meta, &meta)

	d := Datapoint{
		ID:           r.ID,
		Title:        clean(str(attrs["title"]), maxTextRunes),
		GA:           clean(str(meta["ga"]), maxTextRunes),
		DPT:          clean(str(meta["dpt"]), maxTextRunes),
		DPTAtCapture: clean(str(meta["knx:dptAtCapture"]), maxTextRunes),
		DatapointID:  clean(str(meta["datapointId"]), maxTextRunes),
		ValueType:    clean(str(attrs["valueType"]), maxTextRunes),
		Readable:     boolean(attrs["readable"]),
		Writable:     boolean(attrs["writable"]),
		Value:        attrs["value"],
	}
	for _, t := range strList(attrs["datapointType"]) {
		d.Types = append(d.Types, clean(t, maxTextRunes))
	}
	if ts := str(attrs["timestamp"]); ts != "" {
		if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			d.Timestamp = t
		}
	}
	// Without meta.hasCurrentState the value decides.
	if has := boolean(meta["hasCurrentState"]); has != nil {
		d.HasState = *has
	} else {
		d.HasState = !isNull(d.Value)
	}

	d.nameLower = strings.ToLower(d.Name())
	d.gaLower = strings.ToLower(d.GA)
	d.dptLower = strings.ToLower(d.DPT)
	d.idLower = strings.ToLower(d.ID)
	return d
}

func str(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

func boolean(raw json.RawMessage) *bool {
	var b bool
	if json.Unmarshal(raw, &b) != nil {
		return nil
	}
	return &b
}

func strList(raw json.RawMessage) []string {
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	if s := str(raw); s != "" {
		return []string{s}
	}
	return nil
}

// clean makes gateway text safe to show on one line and bounds its length.
func clean(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > limit {
		s = string([]rune(s)[:limit]) + "…"
	}
	return s
}

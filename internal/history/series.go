// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package history

import (
	"encoding/json"
	"math"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

// Series is the events of one range in ascending order of time, kept compact:
// a month of a busy datapoint is a million events, so the repeating texts
// (values, DPTs, group addresses) are stored once. A Series is not changed
// once it is shared.
type Series struct {
	rows   []row
	values []string
	types  []string
	dpts   []string
	gas    []string

	// The lookups are only needed while the series is built.
	valueIdx, typeIdx, dptIdx, gaIdx map[string]uint32
}

type row struct {
	nanos    int64
	value    uint32
	vtype    uint16
	dpt      uint16
	ga       uint16
	imported bool
}

// NewSeries builds a series from events in ascending order of time. It
// exists for callers that have events at hand; a traversal uses add.
func NewSeries(events []Event) *Series {
	s := &Series{}
	for _, e := range events {
		_ = s.add(e)
	}
	s.seal()
	return s
}

// Len is the number of events; a nil series has none.
func (s *Series) Len() int {
	if s == nil {
		return 0
	}
	return len(s.rows)
}

// At returns the i-th event in ascending order of time. The event has no ID:
// it only served to see whether a page repeated an event.
func (s *Series) At(i int) Event {
	r := s.rows[i]
	e := Event{
		Time:         time.Unix(0, r.nanos).UTC(),
		ValueType:    s.types[r.vtype],
		DPTAtCapture: s.dpts[r.dpt],
		GA:           s.gas[r.ga],
		Imported:     r.imported,
	}
	if v := s.values[r.value]; v != "" {
		e.Value = json.RawMessage(v)
	}
	return e
}

// Time is the time of the i-th event, without building the event.
func (s *Series) Time(i int) time.Time { return time.Unix(0, s.rows[i].nanos).UTC() }

// The times a row can hold: UnixNano covers 1678 to 2262 only.
var (
	minRowTime = time.Unix(0, math.MinInt64)
	maxRowTime = time.Unix(0, math.MaxInt64)
)

// add appends an event. It fails when the texts of one datapoint do not fit
// the compact tables, or its time is outside what a row holds, which no
// gateway answer does.
func (s *Series) add(e Event) error {
	if e.Time.Before(minRowTime) || e.Time.After(maxRowTime) {
		return &gateway.Error{Kind: gateway.KindInvalid}
	}
	if s.valueIdx == nil {
		s.valueIdx, s.typeIdx, s.dptIdx, s.gaIdx = map[string]uint32{}, map[string]uint32{}, map[string]uint32{}, map[string]uint32{}
	}
	value, ok1 := intern(&s.values, s.valueIdx, string(e.Value), math.MaxUint32)
	vtype, ok2 := intern(&s.types, s.typeIdx, e.ValueType, math.MaxUint16)
	dpt, ok3 := intern(&s.dpts, s.dptIdx, e.DPTAtCapture, math.MaxUint16)
	ga, ok4 := intern(&s.gas, s.gaIdx, e.GA, math.MaxUint16)
	if !(ok1 && ok2 && ok3 && ok4) {
		return &gateway.Error{Kind: gateway.KindInvalid}
	}
	s.rows = append(s.rows, row{
		nanos: e.Time.UnixNano(), value: value, vtype: uint16(vtype), dpt: uint16(dpt), ga: uint16(ga), imported: e.Imported,
	})
	return nil
}

func intern(table *[]string, index map[string]uint32, text string, limit uint32) (uint32, bool) {
	if i, ok := index[text]; ok {
		return i, true
	}
	if uint64(len(*table)) > uint64(limit) {
		return 0, false
	}
	i := uint32(len(*table))
	*table = append(*table, text)
	index[text] = i
	return i, true
}

// seal drops what only building needed.
func (s *Series) seal() {
	s.valueIdx, s.typeIdx, s.dptIdx, s.gaIdx = nil, nil, nil, nil
}

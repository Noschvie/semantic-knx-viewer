// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package gatewaytest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// HistoryEvent is one stored event of a datapoint's history.
type HistoryEvent struct {
	Time time.Time
	// Value is the stored value: a bool, a number, a string or nil for null.
	Value any
	// ValueType is "boolean", "number" or "string" and is derived from Value
	// when empty; null has none.
	ValueType string
	// DPTAtCapture is the DPT stored with the event; null if empty.
	DPTAtCapture string
	GA           string
	// Imported marks an event imported from knx-lens.
	Imported bool
}

// SetHistory sets the stored events of the datapoint with the public
// resource ID id. A datapoint without them has an empty history.
func (s *Server) SetHistory(id string, events []HistoryEvent) {
	sorted := append([]HistoryEvent(nil), events...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if !sorted[i].Time.Equal(sorted[j].Time) {
			return sorted[i].Time.Before(sorted[j].Time)
		}
		return sorted[i].GA < sorted[j].GA
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history[id] = sorted
}

// historyEvents answers like GET /api/v2/datapoints/{id}/history-events
// (spec 4.2): [start, end) filtered before the limit, keyset paging with a
// cursor bound to id, start, end and limit, asOf frozen by the first request.
func (s *Server) historyEvents(w http.ResponseWriter, r *http.Request, id string) {
	bad := func(detail string) {
		writeJSON(w, http.StatusBadRequest, "application/vnd.api+json", errorBody(400, "Bad Request", detail))
	}
	s.mu.Lock()
	known := false
	for _, dp := range s.datapoints {
		if dp["id"] == id {
			known = true
		}
	}
	events := s.history[id]
	s.mu.Unlock()
	if !known {
		writeJSON(w, http.StatusNotFound, "application/vnd.api+json", errorBody(404, "Not Found", "Datapoint "+id+" not found"))
		return
	}

	q := r.URL.Query()
	start, errStart := time.Parse(time.RFC3339Nano, q.Get("start"))
	end, errEnd := time.Parse(time.RFC3339Nano, q.Get("end"))
	if errStart != nil || errEnd != nil || !start.Before(end) {
		bad("start and end must be RFC 3339 with start before end")
		return
	}
	limit := 500
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 1000 {
			bad("limit must be 1 to 1000")
			return
		}
		limit = n
	}

	// The cursor holds what it is bound to, and where the next page starts.
	bound := strings.Join([]string{id, start.UTC().Format(time.RFC3339Nano), end.UTC().Format(time.RFC3339Nano), strconv.Itoa(limit)}, "|")
	asOf := time.Now().UTC()
	if end.Before(asOf) {
		asOf = end.UTC()
	}
	offset := 0
	if cursor := q.Get("cursor"); cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		parts := strings.Split(string(raw), "#")
		if err != nil || len(parts) != 3 || parts[0] != bound {
			bad("invalid cursor")
			return
		}
		offset, err = strconv.Atoi(parts[1])
		if err != nil || offset < 0 {
			bad("invalid cursor")
			return
		}
		if asOf, err = time.Parse(time.RFC3339Nano, parts[2]); err != nil {
			bad("invalid cursor")
			return
		}
	}

	var inRange []HistoryEvent
	for _, e := range events {
		if !e.Time.Before(start) && e.Time.Before(asOf) {
			inRange = append(inRange, e)
		}
	}
	from := min(offset, len(inRange))
	to := min(from+limit, len(inRange))

	data := make([]map[string]any, 0, to-from)
	for _, e := range inRange[from:to] {
		data = append(data, historyResource(e))
	}
	var next any
	if to < len(inRange) {
		next = base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%s#%d#%s", bound, to, asOf.Format(time.RFC3339Nano))))
	}
	body, _ := json.Marshal(map[string]any{
		"meta": map[string]any{
			"query": map[string]any{
				"datapointId": id,
				"start":       start.UTC().Format(time.RFC3339Nano),
				"end":         end.UTC().Format(time.RFC3339Nano),
				"asOf":        asOf.UTC().Format("2006-01-02T15:04:05.000000Z"),
			},
			"page": map[string]any{"limit": limit, "returned": len(data), "nextCursor": next},
		},
		"data": data,
	})
	writeJSON(w, http.StatusOK, "application/json", string(body))
}

func historyResource(e HistoryEvent) map[string]any {
	valueType := e.ValueType
	if valueType == "" {
		switch e.Value.(type) {
		case bool:
			valueType = "boolean"
		case string:
			valueType = "string"
		case nil:
		default:
			valueType = "number"
		}
	}
	var vt, dpt any
	if valueType != "" {
		vt = valueType
	}
	// An imported event has no DPT at capture, whatever the fixture says
	// (gateway contract, spec 4.2).
	if e.DPTAtCapture != "" && !e.Imported {
		dpt = e.DPTAtCapture
	}
	stamp := e.Time.UTC().Format("2006-01-02T15:04:05.000Z")
	return map[string]any{
		"id":   base64.RawURLEncoding.EncodeToString([]byte(stamp + "|" + e.GA)),
		"type": "history-event",
		"attributes": map[string]any{
			"timestamp": stamp, "value": e.Value, "valueType": vt, "dptAtCapture": dpt,
		},
		"meta": map[string]any{"ga": e.GA, "imported": e.Imported},
	}
}

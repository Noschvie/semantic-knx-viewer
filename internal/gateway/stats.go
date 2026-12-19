// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The typed reads of the health and statistics endpoints (spec 4.3). They are
// vendor extensions, so each answer is checked for the members the pages rely
// on: a missing count or an absent list is an invalid answer, never a zero or
// an empty result, because "no events" and "no answer" must stay apart.

const (
	maxTextRunes = 200
	maxChecks    = 50
	// MaxEventHours is the largest period stats/events accepts.
	MaxEventHours = 8760
)

// HealthCheck is one check of GET /api/v2/health.
type HealthCheck struct {
	Name string
	// Status is "ok", "warn" or "error"; any other value is passed on as sent.
	Status string
	Detail string
}

// Health is the answer of GET /api/v2/health.
type Health struct {
	// Status is the gateway's own overall verdict: healthy, degraded or down.
	Status  string
	Version string
	Checks  []HealthCheck
}

// Health reads the individual health checks of the gateway.
func (c *Client) Health(ctx context.Context) (*Health, error) {
	resp, err := c.get(ctx, "/health", nil)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Status  string `json:"status"`
		Version string `json:"version"`
		Checks  []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Detail string `json:"detail"`
		} `json:"checks"`
	}
	if err := decodeBody(resp, &raw); err != nil {
		return nil, err
	}
	// An empty list of checks would read as "nothing is wrong".
	if len(raw.Checks) == 0 || len(raw.Checks) > maxChecks {
		return nil, invalid(resp, fmt.Sprintf("%d health checks", len(raw.Checks)))
	}
	out := &Health{Status: raw.Status, Version: text(raw.Version)}
	seen := map[string]bool{}
	for _, check := range raw.Checks {
		if check.Name == "" || check.Status == "" {
			return nil, invalid(resp, "health check without name or status")
		}
		// The status uses the first check of a name; a second one could hide
		// an error behind an "ok".
		if seen[check.Name] {
			return nil, invalid(resp, "duplicate health check "+text(check.Name))
		}
		seen[check.Name] = true
		out.Checks = append(out.Checks, HealthCheck{Name: text(check.Name), Status: check.Status, Detail: text(check.Detail)})
	}
	return out, nil
}

// Stats is the answer of GET /api/v2/stats.
type Stats struct {
	Events            int
	States            int
	DatapointMappings int
	SemanticResources int
	// FirstEvent and LastEvent are the zero time when no event is stored.
	FirstEvent time.Time
	LastEvent  time.Time
	// DatabaseSize is the size as formatted by the gateway, e.g. "128 MB".
	DatabaseSize string
}

// Stats reads the database statistics. It counts all events, so callers
// cache it (spec 4.1).
func (c *Client) Stats(ctx context.Context) (*Stats, error) {
	resp, err := c.get(ctx, "/stats", nil)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Counts *struct {
			Events            *int `json:"events"`
			States            *int `json:"states"`
			DatapointMappings *int `json:"datapointMappings"`
			SemanticResources *int `json:"semanticResources"`
		} `json:"counts"`
		EventRange *struct {
			First *string `json:"firstEventISO"`
			Last  *string `json:"lastEventISO"`
		} `json:"eventRange"`
		Database struct {
			Size string `json:"size"`
		} `json:"database"`
	}
	if err := decodeBody(resp, &raw); err != nil {
		return nil, err
	}
	if raw.Counts == nil || raw.Counts.Events == nil || raw.Counts.States == nil || raw.Counts.DatapointMappings == nil {
		return nil, invalid(resp, "statistics without counts")
	}
	if raw.EventRange == nil {
		return nil, invalid(resp, "statistics without eventRange")
	}
	out := &Stats{
		Events:            *raw.Counts.Events,
		States:            *raw.Counts.States,
		DatapointMappings: *raw.Counts.DatapointMappings,
		DatabaseSize:      text(raw.Database.Size),
	}
	if raw.Counts.SemanticResources != nil {
		out.SemanticResources = *raw.Counts.SemanticResources
	}
	if out.Events < 0 || out.States < 0 || out.DatapointMappings < 0 || out.SemanticResources < 0 {
		return nil, invalid(resp, "negative count")
	}
	var parseErr error
	if out.FirstEvent, parseErr = optionalTime(raw.EventRange.First); parseErr != nil {
		return nil, invalid(resp, "firstEventISO: "+parseErr.Error())
	}
	if out.LastEvent, parseErr = optionalTime(raw.EventRange.Last); parseErr != nil {
		return nil, invalid(resp, "lastEventISO: "+parseErr.Error())
	}
	// Stored events without a range would read as "no event stored yet". The
	// reverse (a range with a count of 0) is not checked: the gateway counts
	// and reads the range in separate queries, so the very first event can
	// fall in between.
	if out.Events > 0 && (out.FirstEvent.IsZero() || out.LastEvent.IsZero()) {
		return nil, invalid(resp, "events counted but no eventRange")
	}
	return out, nil
}

// HourBucket is the number of events in one UTC hour.
type HourBucket struct {
	Hour  time.Time
	Count int
}

// EventStats is the answer of GET /api/v2/stats/events.
type EventStats struct {
	// Since and Hours are the period the gateway answered for; its end is the
	// gateway's clock at the time of the request.
	Since time.Time
	Hours int
	// TotalEvents counts the events in the period.
	TotalEvents int
	// Hourly has only the hours with events (spec 4.1): an hour that is
	// missing within the period is a true zero.
	Hourly []HourBucket
}

// Until is the end of the period, the gateway's time of the request.
func (e *EventStats) Until() time.Time { return e.Since.Add(time.Duration(e.Hours) * time.Hour) }

// EventStats reads the events of the last hours (1 to MaxEventHours).
func (c *Client) EventStats(ctx context.Context, hours int) (*EventStats, error) {
	if hours < 1 || hours > MaxEventHours {
		return nil, &Error{Kind: KindInvalid, cause: fmt.Errorf("hours %d out of range", hours)}
	}
	// The viewer needs only the total and the hours: fields=hourly spares the
	// gateway its COUNT(DISTINCT …) queries, and the total is then the sum of
	// the hours (gateway #110). A gateway before that ignores the parameter and
	// sends the full answer, which reads the same.
	resp, err := c.get(ctx, "/stats/events", url.Values{"hours": {strconv.Itoa(hours)}, "fields": {"hourly"}})
	if err != nil {
		return nil, err
	}
	var raw struct {
		Period *struct {
			Hours    *int    `json:"hours"`
			SinceISO *string `json:"sinceISO"`
		} `json:"period"`
		Summary *struct {
			TotalEvents *int `json:"total_events"`
		} `json:"summary"`
		Hourly *[]struct {
			HourISO string `json:"hourISO"`
			Count   *int   `json:"count"`
		} `json:"hourly"`
	}
	if err := decodeBody(resp, &raw); err != nil {
		return nil, err
	}
	if raw.Period == nil || raw.Period.Hours == nil || raw.Period.SinceISO == nil {
		return nil, invalid(resp, "event statistics without period")
	}
	if raw.Summary == nil || raw.Summary.TotalEvents == nil || *raw.Summary.TotalEvents < 0 {
		return nil, invalid(resp, "event statistics without total_events")
	}
	if raw.Hourly == nil {
		return nil, invalid(resp, "event statistics without hourly")
	}
	out := &EventStats{Hours: *raw.Period.Hours, TotalEvents: *raw.Summary.TotalEvents}
	if out.Hours != hours {
		return nil, invalid(resp, fmt.Sprintf("asked for %d hours, got %d", hours, out.Hours))
	}
	if out.Since, err = time.Parse(time.RFC3339Nano, *raw.Period.SinceISO); err != nil {
		return nil, invalid(resp, "sinceISO: "+err.Error())
	}
	seen := map[time.Time]bool{}
	for _, row := range *raw.Hourly {
		hour, err := time.Parse(time.RFC3339Nano, row.HourISO)
		if err != nil || row.Count == nil || *row.Count < 0 {
			return nil, invalid(resp, "malformed hourly bucket")
		}
		hour = hour.UTC()
		// The gateway buckets by whole UTC hours; any other instant would
		// vanish from the hourly chart but still count per day.
		if !hour.Equal(hour.Truncate(time.Hour)) {
			return nil, invalid(resp, "hourly bucket not on a whole hour")
		}
		if seen[hour] {
			return nil, invalid(resp, "duplicate hourly bucket")
		}
		seen[hour] = true
		out.Hourly = append(out.Hourly, HourBucket{Hour: hour, Count: *row.Count})
	}
	return out, nil
}

// TopDatapoint is one entry of GET /api/v2/stats/top-active.
type TopDatapoint struct {
	// ID is the public resource ID; empty for events that cannot be assigned
	// to a datapoint of the REST API (no link possible).
	ID string
	// GA is the group address.
	GA         string
	EventCount int
	// Name is the datapoint name; empty if the gateway has none.
	Name string
	// CurrentValue is the value as the gateway formats it, without a unit
	// (units are not reliably delivered, spec 4.1); empty if unknown.
	CurrentValue string
}

// TopActive reads the most active datapoints of the last hours.
func (c *Client) TopActive(ctx context.Context, hours, limit int) ([]TopDatapoint, error) {
	if hours < 1 || hours > MaxEventHours || limit < 1 || limit > MaxPageSize {
		return nil, &Error{Kind: KindInvalid, cause: fmt.Errorf("hours %d or limit %d out of range", hours, limit)}
	}
	resp, err := c.get(ctx, "/stats/top-active", url.Values{"hours": {strconv.Itoa(hours)}, "limit": {strconv.Itoa(limit)}})
	if err != nil {
		return nil, err
	}
	var raw struct {
		Datapoints *[]struct {
			ID           *string         `json:"id"`
			GA           string          `json:"ga"`
			EventCount   *int            `json:"eventCount"`
			CurrentValue json.RawMessage `json:"currentValue"`
			Name         *string         `json:"datapointName"`
		} `json:"datapoints"`
	}
	if err := decodeBody(resp, &raw); err != nil {
		return nil, err
	}
	if raw.Datapoints == nil {
		return nil, invalid(resp, "top-active without datapoints")
	}
	if len(*raw.Datapoints) > limit {
		return nil, invalid(resp, fmt.Sprintf("top-active with %d entries for a limit of %d", len(*raw.Datapoints), limit))
	}
	out := make([]TopDatapoint, 0, len(*raw.Datapoints))
	for _, row := range *raw.Datapoints {
		if row.EventCount == nil || *row.EventCount < 0 {
			return nil, invalid(resp, "top-active entry without eventCount")
		}
		entry := TopDatapoint{GA: text(row.GA), EventCount: *row.EventCount, CurrentValue: plainValue(row.CurrentValue)}
		if row.ID != nil {
			entry.ID = *row.ID
		}
		if row.Name != nil {
			entry.Name = text(*row.Name)
		}
		out = append(out, entry)
	}
	return out, nil
}

func optionalTime(value *string) (time.Time, error) {
	if value == nil || *value == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, *value)
}

// text shortens a string from the gateway and drops control characters, so
// one odd value cannot break a page layout.
func text(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxTextRunes {
		s = string([]rune(s)[:maxTextRunes]) + "…"
	}
	return s
}

// plainValue turns a JSON scalar into text; null, objects and arrays are
// "unknown" (empty). "N/A" is the gateway's own placeholder for no value.
func plainValue(raw json.RawMessage) string {
	var v any
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil {
		return ""
	}
	switch v := v.(type) {
	case string:
		if v == "N/A" {
			return ""
		}
		return text(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

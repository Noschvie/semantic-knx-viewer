// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package gateway

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

const (
	statsRoute  = "GET /api/v2/stats"
	eventsRoute = "GET /api/v2/stats/events"
	topRoute    = "GET /api/v2/stats/top-active"
)

func TestHealth(t *testing.T) {
	h := newHarness(t)
	got, err := h.client.Health(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "degraded" || got.Version != "2026.12.18" {
		t.Errorf("health = %+v", got)
	}
	names := map[string]string{}
	for _, c := range got.Checks {
		names[c.Name] = c.Status
	}
	if names["database"] != "ok" || names["knx"] != "error" || names["semantic"] != "ok" || len(names) != 3 {
		t.Errorf("checks = %v", names)
	}
}

func TestStats(t *testing.T) {
	h := newHarnessFor(t, gatewaytest.New(t, gatewaytest.WithDatapoints(438)))
	got, err := h.client.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Every seventh fixture datapoint (GA-6) has no current state.
	if got.Events != 48210 || got.States != 438-62 || got.DatapointMappings != 438 || got.DatabaseSize != "128 MB" {
		t.Errorf("stats = %+v", got)
	}
	if got.FirstEvent.IsZero() || !got.LastEvent.After(got.FirstEvent) {
		t.Errorf("event range = %s to %s", got.FirstEvent, got.LastEvent)
	}
}

func TestStatsWithoutEvents(t *testing.T) {
	h := newHarness(t)
	h.gw.Always(statsRoute, gatewaytest.Raw(200, "application/json",
		`{"counts":{"events":0,"states":0,"datapointMappings":3,"semanticResources":0},"eventRange":{"firstEventISO":null,"lastEventISO":null},"database":{"size":"8 MB"}}`))
	got, err := h.client.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !got.FirstEvent.IsZero() || !got.LastEvent.IsZero() || got.Events != 0 {
		t.Errorf("stats = %+v, want no events and no event range", got)
	}
}

func TestEventStats(t *testing.T) {
	h := newHarness(t)
	got, err := h.client.EventStats(context.Background(), 48)
	if err != nil {
		t.Fatal(err)
	}
	if got.Hours != 48 || len(got.Hourly) == 0 || got.TotalEvents == 0 {
		t.Fatalf("event stats = %+v", got)
	}
	sum := 0
	for _, b := range got.Hourly {
		if b.Hour.Minute() != 0 || b.Hour.Location() != time.UTC {
			t.Errorf("bucket %s is not a UTC hour", b.Hour)
		}
		sum += b.Count
	}
	if sum != got.TotalEvents {
		t.Errorf("buckets add up to %d, total is %d", sum, got.TotalEvents)
	}
	if until := got.Until(); until.Before(time.Now().Add(-time.Minute)) || until.After(time.Now().Add(time.Minute)) {
		t.Errorf("period %s to %s", got.Since, until)
	}
	if h.gw.Requests()[len(h.gw.Requests())-1].Query.Get("hours") != "48" {
		t.Error("hours not sent")
	}
}

func TestEventStatsRejectsBadHours(t *testing.T) {
	h := newHarness(t)
	for _, hours := range []int{0, -1, MaxEventHours + 1} {
		_, err := h.client.EventStats(context.Background(), hours)
		wantKind(t, err, KindInvalid)
	}
	if len(h.gw.Requests()) != 0 {
		t.Error("an invalid request reached the gateway")
	}
}

func TestTopActive(t *testing.T) {
	h := newHarness(t)
	got, err := h.client.TopActive(context.Background(), 24, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("%d entries, want 5", len(got))
	}
	// The fixture values: binary, scaling, float, text, an array (no plain
	// value).
	values := []string{"1", "62", "21.4", "Welcome home", ""}
	for i, entry := range got {
		if entry.ID == "" || entry.GA == "" || entry.EventCount <= 0 || entry.Name == "" || entry.CurrentValue != values[i] {
			t.Errorf("entry %d = %+v", i, entry)
		}
		if i > 0 && entry.EventCount > got[i-1].EventCount {
			t.Errorf("entry %d is busier than the one before", i)
		}
	}
}

func TestTopActiveEntryWithoutID(t *testing.T) {
	h := newHarness(t)
	h.gw.Always(topRoute, gatewaytest.Raw(200, "application/json", `{"datapoints":[
		{"id":null,"ga":"1/2/3","datapointId":"GA-1/2/3","eventCount":7,"currentValue":null,"datapointName":null,"dpt":null},
		{"id":"abc","ga":"1/2/4","eventCount":3,"currentValue":"N/A","datapointName":"Hall"},
		{"id":"def","ga":"1/2/5","eventCount":2,"currentValue":21.5},
		{"id":"ghi","ga":"1/2/6","eventCount":1,"currentValue":{"x":1}}]}`))
	got, err := h.client.TopActive(context.Background(), 24, 5)
	if err != nil {
		t.Fatal(err)
	}
	want := []TopDatapoint{
		{GA: "1/2/3", EventCount: 7},
		{ID: "abc", GA: "1/2/4", EventCount: 3, Name: "Hall"},
		{ID: "def", GA: "1/2/5", EventCount: 2, CurrentValue: "21.5"},
		{ID: "ghi", GA: "1/2/6", EventCount: 1},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestStatisticsAnswersWithMissingPartsAreInvalid(t *testing.T) {
	tests := []struct {
		name, route, body string
		call              func(*Client) error
	}{
		{"stats without counts", statsRoute, `{"eventRange":{}}`, func(c *Client) error { _, err := c.Stats(context.Background()); return err }},
		{"stats with a missing count", statsRoute, `{"counts":{"events":1,"states":1},"eventRange":{}}`, func(c *Client) error { _, err := c.Stats(context.Background()); return err }},
		{"stats without eventRange", statsRoute, `{"counts":{"events":1,"states":1,"datapointMappings":1}}`, func(c *Client) error { _, err := c.Stats(context.Background()); return err }},
		{"stats with a bad time", statsRoute, `{"counts":{"events":1,"states":1,"datapointMappings":1},"eventRange":{"lastEventISO":"yesterday"}}`, func(c *Client) error { _, err := c.Stats(context.Background()); return err }},
		{"stats with a negative count", statsRoute, `{"counts":{"events":-1,"states":1,"datapointMappings":1},"eventRange":{}}`, func(c *Client) error { _, err := c.Stats(context.Background()); return err }},
		{"events without total", eventsRoute, `{"period":{"hours":24,"sinceISO":"2026-12-17T10:00:00Z"},"summary":{},"hourly":[]}`, func(c *Client) error { _, err := c.EventStats(context.Background(), 24); return err }},
		{"events without hourly", eventsRoute, `{"period":{"hours":24,"sinceISO":"2026-12-17T10:00:00Z"},"summary":{"total_events":0}}`, func(c *Client) error { _, err := c.EventStats(context.Background(), 24); return err }},
		{"events for other hours", eventsRoute, `{"period":{"hours":12,"sinceISO":"2026-12-17T10:00:00Z"},"summary":{"total_events":0},"hourly":[]}`, func(c *Client) error { _, err := c.EventStats(context.Background(), 24); return err }},
		{"events with a duplicate bucket", eventsRoute, `{"period":{"hours":24,"sinceISO":"2026-12-17T10:00:00Z"},"summary":{"total_events":2},"hourly":[{"hourISO":"2026-12-17T11:00:00Z","count":1},{"hourISO":"2026-12-17T11:00:00Z","count":1}]}`, func(c *Client) error { _, err := c.EventStats(context.Background(), 24); return err }},
		{"events with a bad bucket", eventsRoute, `{"period":{"hours":24,"sinceISO":"2026-12-17T10:00:00Z"},"summary":{"total_events":2},"hourly":[{"hourISO":"x","count":1}]}`, func(c *Client) error { _, err := c.EventStats(context.Background(), 24); return err }},
		{"top-active without list", topRoute, `{}`, func(c *Client) error { _, err := c.TopActive(context.Background(), 24, 5); return err }},
		{"top-active without count", topRoute, `{"datapoints":[{"id":"a","ga":"1/1/1"}]}`, func(c *Client) error { _, err := c.TopActive(context.Background(), 24, 5); return err }},
		{"health without checks", "GET /api/v2/health", `{"status":"healthy","checks":[]}`, func(c *Client) error { _, err := c.Health(context.Background()); return err }},
		{"health with an unnamed check", "GET /api/v2/health", `{"status":"healthy","checks":[{"status":"ok"}]}`, func(c *Client) error { _, err := c.Health(context.Background()); return err }},
		{"stats with events but no range", statsRoute, `{"counts":{"events":5,"states":1,"datapointMappings":1},"eventRange":{"firstEventISO":null,"lastEventISO":null}}`, func(c *Client) error { _, err := c.Stats(context.Background()); return err }},
		{"events with a bucket off the hour", eventsRoute, `{"period":{"hours":24,"sinceISO":"2026-12-17T10:00:00Z"},"summary":{"total_events":1},"hourly":[{"hourISO":"2026-12-17T11:30:00Z","count":1}]}`, func(c *Client) error { _, err := c.EventStats(context.Background(), 24); return err }},
		{"top-active above the limit", topRoute, `{"datapoints":[{"ga":"1/1/1","eventCount":3},{"ga":"1/1/2","eventCount":2},{"ga":"1/1/3","eventCount":1}]}`, func(c *Client) error { _, err := c.TopActive(context.Background(), 24, 2); return err }},
		{"health with a duplicate check", "GET /api/v2/health", `{"status":"healthy","checks":[{"name":"knx","status":"error"},{"name":"knx","status":"ok"}]}`, func(c *Client) error { _, err := c.Health(context.Background()); return err }},
		{"health that is not json", "GET /api/v2/health", `<html>`, func(c *Client) error { _, err := c.Health(context.Background()); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.gw.Always(tt.route, gatewaytest.Raw(200, "application/json", tt.body))
			wantKind(t, tt.call(h.client), KindInvalid)
		})
	}
}

func TestStatisticsErrorsAreMapped(t *testing.T) {
	h := newHarness(t)
	h.gw.Always(statsRoute, gatewaytest.Respond(http.StatusInternalServerError))
	_, err := h.client.Stats(context.Background())
	gwErr := wantKind(t, err, KindServer)
	if gwErr.Attempts != 3 {
		t.Errorf("attempts = %d, want 3", gwErr.Attempts)
	}
	if strings.Contains(err.Error(), "SQLITE") {
		t.Error("gateway detail leaked into the error")
	}

	h.gw.Always("GET /api/v2/health", gatewaytest.Respond(http.StatusNotFound))
	_, err = h.client.Health(context.Background())
	wantKind(t, err, KindNotFound)
}

func TestTextIsCleaned(t *testing.T) {
	if got := text("a\tb\nc\x00d  "); got != "a b c d" {
		t.Errorf("text() = %q", got)
	}
	long := strings.Repeat("ä", maxTextRunes+10)
	if got := text(long); len([]rune(got)) != maxTextRunes+1 || !strings.HasSuffix(got, "…") {
		t.Errorf("text(long) has %d runes", len([]rune(got)))
	}
}

// The viewer asks only for the hours (gateway #110); a gateway before #110
// ignores the parameter, and its full answer reads the same.
func TestEventStatsAskOnlyForTheHours(t *testing.T) {
	h := newHarness(t)
	got, err := h.client.EventStats(context.Background(), 24)
	if err != nil {
		t.Fatal(err)
	}
	var query url.Values
	for _, r := range h.gw.Requests() {
		if r.Route() == eventsRoute {
			query = r.Query
		}
	}
	if query.Get("fields") != "hourly" || query.Get("hours") != "24" {
		t.Errorf("query = %v, want hours=24 and fields=hourly", query)
	}
	sum := 0
	for _, b := range got.Hourly {
		sum += b.Count
	}
	if got.TotalEvents != sum || sum == 0 {
		t.Errorf("total %d, sum of the hours %d", got.TotalEvents, sum)
	}

	// The full answer of an older gateway, with unique_* and byType.
	h.gw.Always(eventsRoute, gatewaytest.Raw(200, "application/json",
		`{"period":{"hours":24,"sinceISO":"2026-12-17T08:00:00Z"},"summary":{"total_events":7,"unique_gas":3,"unique_sources":2,"unique_datapoints":3},"hourly":[{"hourISO":"2026-12-18T07:00:00Z","count":7}],"byType":[{"event_type":"GroupValue_Write","count":"7"}]}`))
	if full, err := h.client.EventStats(context.Background(), 24); err != nil || full.TotalEvents != 7 {
		t.Errorf("full answer = %+v, %v", full, err)
	}
}

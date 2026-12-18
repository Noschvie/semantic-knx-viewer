// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package history

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// newClock starts the clock at the real time, so the fake gateway, which
// takes its own time for asOf, agrees with the range the service asks for.
func newClock() *clock { return &clock{t: time.Now().UTC()} }

func newService(t *testing.T, gw *gatewaytest.Server) (*Service, *clock) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client, err := gateway.New(gateway.Config{
		BaseURL: gw.URL, ClientID: gatewaytest.ClientID, ClientSecret: gatewaytest.ClientSecret,
		Timeout: 5 * time.Second, MaxAttempts: 1, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	clk := newClock()
	return New(client, Config{TTL: time.Minute, Now: clk.now, Logger: logger}), clk
}

func recent(t *testing.T, s *Service, id string, force bool) Snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.Read(ctx, Query{ID: id, DPT: "9.001"}, force)
}

func route(id string) string { return "GET /api/v2/datapoints/" + id + "/history-events" }

// storedEvents are n events, one per second, ending shortly before now.
func storedEvents(n int) []gatewaytest.HistoryEvent {
	out := make([]gatewaytest.HistoryEvent, n)
	base := time.Now().UTC().Add(-time.Hour)
	for i := range out {
		out[i] = gatewaytest.HistoryEvent{
			Time: base.Add(time.Duration(i) * time.Second), Value: fmt.Sprintf("%d.5", i%40), DPTAtCapture: "9.001", GA: "2/1/1",
		}
	}
	return out
}

func TestRecentReadsAllPagesOfTheLast24Hours(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	gw.SetHistory(id, storedEvents(2500))
	s, _ := newService(t, gw)

	snap := recent(t, s, id, false)
	if !snap.Complete || snap.Err != nil || snap.Pending || snap.Scanning || snap.Events.Len() != 2500 {
		t.Fatalf("snapshot: complete %v err %v pending %v events %d", snap.Complete, snap.Err, snap.Pending, snap.Events.Len())
	}
	if n := gw.Count(route(id)); n != 3 {
		t.Errorf("requests = %d, want 3 pages of 1000", n)
	}
	if snap.End.Sub(snap.Start) != 24*time.Hour {
		t.Errorf("range = %v to %v", snap.Start, snap.End)
	}
	if snap.AsOf.IsZero() || snap.AsOf.After(snap.End) {
		t.Errorf("asOf = %v, end = %v", snap.AsOf, snap.End)
	}
	for i := 1; i < snap.Events.Len(); i++ {
		if snap.Events.Time(i).Before(snap.Events.Time(i - 1)) {
			t.Fatal("events are not in ascending order")
		}
	}

	// Every page repeated start, end and limit, and the later ones the cursor.
	reqs := gw.Requests()
	var first, second url.Values
	for _, r := range reqs {
		if r.Route() != route(id) {
			continue
		}
		if first == nil {
			first = r.Query
		} else if second == nil {
			second = r.Query
		}
	}
	if first.Get("cursor") != "" || second.Get("cursor") == "" {
		t.Errorf("cursors: %q, %q", first.Get("cursor"), second.Get("cursor"))
	}
	for _, key := range []string{"start", "end", "limit"} {
		if first.Get(key) == "" || first.Get(key) != second.Get(key) {
			t.Errorf("%s changed between pages: %q, %q", key, first.Get(key), second.Get(key))
		}
	}
	if first.Get("limit") != "1000" {
		t.Errorf("limit = %q", first.Get("limit"))
	}
}

func TestOnlyEventsOfTheRangeAreRead(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	now := time.Now().UTC()
	gw.SetHistory(id, []gatewaytest.HistoryEvent{
		{Time: now.Add(-25 * time.Hour), Value: "1.5", GA: "2/1/1"},
		{Time: now.Add(-23 * time.Hour), Value: "2.5", GA: "2/1/1"},
	})
	s, _ := newService(t, gw)
	if snap := recent(t, s, id, false); snap.Events.Len() != 1 || !snap.Complete {
		t.Errorf("events = %d, complete %v", snap.Events.Len(), snap.Complete)
	}
}

func TestEmptyHistoryIsCompleteAndNotAnError(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	s, _ := newService(t, gw)

	snap := recent(t, s, id, false)
	if !snap.Complete || snap.Err != nil || snap.Events.Len() != 0 || snap.Pending {
		t.Errorf("snapshot: complete %v err %v events %d pending %v", snap.Complete, snap.Err, snap.Events.Len(), snap.Pending)
	}
}

func TestFailureOnALaterPageKeepsWhatWasReadAsIncomplete(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	gw.SetHistory(id, storedEvents(2500))
	gw.Script(route(id), gatewaytest.Step{}, gatewaytest.Respond(500))
	s, _ := newService(t, gw)

	snap := recent(t, s, id, false)
	if snap.Complete || snap.Err == nil || gateway.KindOf(snap.Err) != gateway.KindServer {
		t.Fatalf("complete %v, err %v", snap.Complete, snap.Err)
	}
	if snap.Events.Len() != 1000 {
		t.Errorf("events = %d, want the 1000 of the first page", snap.Events.Len())
	}
}

func TestFailureWithoutAnyPage(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	gw.Always(route(id), gatewaytest.Respond(500))
	s, _ := newService(t, gw)

	snap := recent(t, s, id, false)
	if snap.Complete || snap.Err == nil || snap.Events.Len() != 0 || snap.Pending {
		t.Errorf("snapshot: complete %v err %v events %d pending %v", snap.Complete, snap.Err, snap.Events.Len(), snap.Pending)
	}
}

func TestAnOlderCompleteHistoryIsKeptAfterAFailedRefresh(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	gw.SetHistory(id, storedEvents(30))
	s, clk := newService(t, gw)
	if snap := recent(t, s, id, false); !snap.Complete || snap.Events.Len() != 30 {
		t.Fatalf("first read: %+v", snap.Err)
	}

	gw.Always(route(id), gatewaytest.Respond(500))
	clk.advance(2 * time.Minute)
	snap := recent(t, s, id, false)
	if !snap.Complete || snap.Events.Len() != 30 || snap.Err == nil {
		t.Errorf("complete %v, events %d, err %v: the older history must stay, marked with the error", snap.Complete, snap.Events.Len(), snap.Err)
	}

	gw.Reset()
	clk.advance(time.Minute)
	if snap := recent(t, s, id, false); snap.Err != nil || !snap.Complete {
		t.Errorf("after recovery: err %v", snap.Err)
	}
}

func TestCacheIsSharedAndExpires(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	gw.SetHistory(id, storedEvents(10))
	s, clk := newService(t, gw)

	for range 5 {
		recent(t, s, id, false)
	}
	if n := gw.Count(route(id)); n != 1 {
		t.Fatalf("requests within the TTL = %d, want 1", n)
	}

	recent(t, s, id, true) // too young for a forced read
	if n := gw.Count(route(id)); n != 1 {
		t.Errorf("a forced read right after the last one asked again: %d", n)
	}
	clk.advance(6 * time.Second)
	recent(t, s, id, true)
	if n := gw.Count(route(id)); n != 2 {
		t.Errorf("a forced read after the minimum age: %d requests, want 2", n)
	}
	clk.advance(2 * time.Minute)
	recent(t, s, id, false)
	if n := gw.Count(route(id)); n != 3 {
		t.Errorf("after the TTL: %d requests, want 3", n)
	}
}

func TestConcurrentSessionsShareOneTraversal(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	gw.SetHistory(id, storedEvents(10))
	gw.Script(route(id), gatewaytest.Slow(300*time.Millisecond))
	s, _ := newService(t, gw)

	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if snap := recent(t, s, id, false); !snap.Complete || snap.Events.Len() != 10 {
				t.Errorf("snapshot: complete %v events %d", snap.Complete, snap.Events.Len())
			}
		}()
	}
	wg.Wait()
	if n := gw.Count(route(id)); n != 1 {
		t.Errorf("requests = %d, want 1 for five sessions", n)
	}
}

func TestASlowFirstReadIsPending(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	gw.Script(route(id), gatewaytest.Slow(500*time.Millisecond))
	s, _ := newService(t, gw)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	snap := s.Read(ctx, Query{ID: id, DPT: "9.001"}, false)
	if !snap.Pending || !snap.Scanning || snap.Complete {
		t.Errorf("pending %v scanning %v complete %v", snap.Pending, snap.Scanning, snap.Complete)
	}
	if snap := recent(t, s, id, false); snap.Pending || !snap.Complete {
		t.Errorf("after the wait: pending %v complete %v", snap.Pending, snap.Complete)
	}
}

func TestUnknownDatapointAndNoGateway(t *testing.T) {
	gw := gatewaytest.New(t)
	s, _ := newService(t, gw)
	if snap := recent(t, s, "no-such-id", false); gateway.KindOf(snap.Err) != gateway.KindNotFound || snap.Complete {
		t.Errorf("unknown ID: %v", snap.Err)
	}
	if snap := recent(t, s, "", false); gateway.KindOf(snap.Err) != gateway.KindNotFound {
		t.Errorf("empty ID: %v", snap.Err)
	}
	if snap := recent(t, New(nil, Config{}), "x", false); !errors.Is(snap.Err, ErrNotConfigured) || snap.Pending {
		t.Errorf("no gateway: %v", snap.Err)
	}
}

func TestTheCacheKeepsAFewDatapoints(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithDatapoints(40))
	s, _ := newService(t, gw)
	for _, id := range gw.DatapointIDs()[:3*maxEntries] {
		recent(t, s, id, false)
	}
	s.mu.Lock()
	n := len(s.entries)
	s.mu.Unlock()
	if n > maxEntries {
		t.Errorf("%d datapoints cached, want at most %d", n, maxEntries)
	}
}

// stub is a gateway that answers with prepared pages, for the answers a
// gateway that keeps its contract does not give.
type stub struct {
	pages []page
	calls []url.Values
	// fail maps the index of a request to the error it gets.
	fail map[int]error
}

type page struct {
	events []gateway.Resource
	// meta is the top-level meta member.
	meta string
}

func (s *stub) GetCollection(_ context.Context, _ string, query url.Values) (*gateway.Collection, error) {
	s.calls = append(s.calls, maps.Clone(query))
	n := len(s.calls) - 1
	if err := s.fail[n]; err != nil {
		return nil, err
	}
	if n >= len(s.pages) {
		n = len(s.pages) - 1
	}
	return &gateway.Collection{Data: s.pages[n].events, Meta: json.RawMessage(s.pages[n].meta)}, nil
}

func resource(id, timestamp, value string) gateway.Resource {
	return gateway.Resource{
		ID: id, Type: "history-event",
		Attributes: json.RawMessage(fmt.Sprintf(`{"timestamp":%q,"value":%s,"valueType":"number","dptAtCapture":"9.001"}`, timestamp, value)),
		Meta:       json.RawMessage(`{"ga":"1/2/3","imported":false}`),
	}
}

func meta(asOf string, next string) string {
	cursor := "null"
	if next != "" {
		cursor = strconv.Quote(next)
	}
	return fmt.Sprintf(`{"query":{"asOf":%q},"page":{"limit":1000,"returned":1,"nextCursor":%s}}`, asOf, cursor)
}

func stubbed(t *testing.T, pages ...page) Snapshot {
	t.Helper()
	return stubbedWith(t, Config{}, pages...)
}

func stubbedWith(t *testing.T, cfg Config, pages ...page) Snapshot {
	t.Helper()
	s := New(&stub{pages: pages}, cfg)
	return recent(t, s, "dp", false)
}

func TestTheTraversalDoesNotClaimWhatItCannotKnow(t *testing.T) {
	const asOf = "2026-12-18T07:00:00.000000Z"
	one := func(id string) []gateway.Resource {
		return []gateway.Resource{resource(id, "2026-12-18T06:00:00Z", `1`)}
	}

	tests := []struct {
		name  string
		pages []page
		want  error
		kind  gateway.Kind
	}{
		{"a repeated event", []page{{one("a"), meta(asOf, "c1")}, {one("a"), meta(asOf, "")}}, ErrChanged, 0},
		{"another upper bound on a later page", []page{{one("a"), meta(asOf, "c1")}, {one("b"), meta("2026-12-18T07:00:05.000000Z", "")}}, ErrChanged, 0},
		{"no meta.page", []page{{one("a"), `{"query":{}}`}}, nil, gateway.KindInvalid},
		{"no nextCursor", []page{{one("a"), `{"page":{"limit":1000}}`}}, nil, gateway.KindInvalid},
		{"a cursor that does not advance", []page{{one("a"), meta(asOf, "c1")}, {one("b"), meta(asOf, "c1")}}, nil, gateway.KindInvalid},
		{"an empty page with more to come", []page{{one("a"), meta(asOf, "c1")}, {nil, meta(asOf, "c2")}}, nil, gateway.KindInvalid},
		{"an empty cursor", []page{{one("a"), meta(asOf, "c1")}, {one("b"), `{"query":{"asOf":"` + asOf + `"},"page":{"nextCursor":""}}`}}, nil, gateway.KindInvalid},
		{"an upper bound that does not parse", []page{{one("a"), meta(asOf, "c1")}, {one("b"), `{"query":{"asOf":"later"},"page":{"nextCursor":null}}`}}, nil, gateway.KindInvalid},
		{"an upper bound only on the first page", []page{{one("a"), meta(asOf, "c1")}, {one("b"), `{"page":{"nextCursor":null}}`}}, nil, gateway.KindInvalid},
		{"an event without a timestamp", []page{{[]gateway.Resource{resource("a", "yesterday", `1`)}, meta(asOf, "")}}, nil, gateway.KindInvalid},
	}
	for _, tt := range tests {
		snap := stubbed(t, tt.pages...)
		if snap.Complete || snap.Err == nil {
			t.Errorf("%s: complete %v, err %v", tt.name, snap.Complete, snap.Err)
			continue
		}
		if tt.want != nil && !errors.Is(snap.Err, tt.want) {
			t.Errorf("%s: err = %v, want %v", tt.name, snap.Err, tt.want)
		}
		if tt.kind != 0 && gateway.KindOf(snap.Err) != tt.kind {
			t.Errorf("%s: kind = %v, want %v", tt.name, gateway.KindOf(snap.Err), tt.kind)
		}
	}
}

func TestMoreEventsThanTheViewerReadsAreNotComplete(t *testing.T) {
	const limit = 50
	events := make([]gateway.Resource, 0, limit+1)
	for i := 0; i <= limit; i++ {
		events = append(events, resource(strconv.Itoa(i), "2026-12-18T06:00:00Z", `1`))
	}
	cfg := Config{MaxEvents: limit}
	snap := stubbedWith(t, cfg, page{events, meta("2026-12-18T07:00:00.000000Z", "")})
	if snap.Complete || !errors.Is(snap.Err, ErrTooMany) || snap.Events.Len() != limit {
		t.Errorf("complete %v, err %v, events %d", snap.Complete, snap.Err, snap.Events.Len())
	}

	snap = stubbedWith(t, cfg, page{events[:limit], meta("2026-12-18T07:00:00.000000Z", "")})
	if !snap.Complete || snap.Err != nil || snap.Events.Len() != limit {
		t.Errorf("exactly the limit: complete %v, err %v, events %d", snap.Complete, snap.Err, snap.Events.Len())
	}
}

func TestEventsOutOfOrderAreNotComplete(t *testing.T) {
	const asOf = "2026-12-18T07:00:00.000000Z"
	later := resource("a", "2026-12-18T06:00:05Z", `1`)
	earlier := resource("b", "2026-12-18T06:00:00Z", `1`)
	snap := stubbed(t, page{[]gateway.Resource{later}, meta(asOf, "c1")}, page{[]gateway.Resource{earlier}, meta(asOf, "")})
	if snap.Complete || !errors.Is(snap.Err, ErrChanged) {
		t.Errorf("complete %v, err %v", snap.Complete, snap.Err)
	}

	// Several events of one millisecond are fine, as long as none repeats.
	tie := []gateway.Resource{resource("a", "2026-12-18T06:00:00Z", `1`), resource("b", "2026-12-18T06:00:00Z", `2`)}
	if snap := stubbed(t, page{tie, meta(asOf, "")}); !snap.Complete || snap.Events.Len() != 2 {
		t.Errorf("a tie: complete %v, err %v, events %d", snap.Complete, snap.Err, snap.Events.Len())
	}
}

func TestAMissingAsOfIsZero(t *testing.T) {
	snap := stubbed(t, page{[]gateway.Resource{resource("a", "2026-12-18T06:00:00Z", `1`)}, `{"page":{"nextCursor":null}}`})
	if !snap.Complete || !snap.AsOf.IsZero() || snap.Events.Len() != 1 {
		t.Errorf("complete %v asOf %v events %d", snap.Complete, snap.AsOf, snap.Events.Len())
	}
}

// A cursor that no longer matches (400 after the first page) starts the
// traversal again once, from the first page.
func TestARejectedCursorRestartsTheTraversalOnce(t *testing.T) {
	const asOf = "2026-12-18T07:00:00.000000Z"
	pages := []page{
		{[]gateway.Resource{resource("a", "2026-12-18T06:00:00Z", `1`)}, meta(asOf, "c1")},
		{}, // the second request fails (below)
		{[]gateway.Resource{resource("a", "2026-12-18T06:00:00Z", `1`)}, meta(asOf, "c2")},
		{[]gateway.Resource{resource("b", "2026-12-18T06:00:10Z", `2`)}, meta(asOf, "")},
	}
	rejected := &gateway.Error{Kind: gateway.KindInvalid, Status: 400}
	src := &stub{pages: pages, fail: map[int]error{1: rejected}}
	snap := recent(t, New(src, Config{}), "dp", false)
	if !snap.Complete || snap.Err != nil || snap.Events.Len() != 2 {
		t.Fatalf("after the restart: complete %v, err %v, events %d", snap.Complete, snap.Err, snap.Events.Len())
	}
	if len(src.calls) != 4 || src.calls[2].Get("cursor") != "" {
		t.Errorf("%d requests, the third with cursor %q; want 4, the third without one", len(src.calls), src.calls[2].Get("cursor"))
	}

	// A second rejection is the answer, not another restart.
	src = &stub{pages: pages, fail: map[int]error{1: rejected, 3: rejected}}
	snap = recent(t, New(src, Config{}), "dp", false)
	if snap.Complete || snap.Err == nil || len(src.calls) != 4 {
		t.Errorf("twice rejected: complete %v, err %v, %d requests", snap.Complete, snap.Err, len(src.calls))
	}

	// A bad request on the first page is a wrong request, not a cursor.
	src = &stub{pages: pages, fail: map[int]error{0: rejected}}
	snap = recent(t, New(src, Config{}), "dp", false)
	if snap.Complete || snap.Err == nil || len(src.calls) != 1 {
		t.Errorf("first page rejected: complete %v, err %v, %d requests", snap.Complete, snap.Err, len(src.calls))
	}
}

// A month of one event every 15 seconds is more than 170,000 events: more than
// a person pages through, but all of them are read and none is dropped (K4).
func TestMoreThan100000EventsAreReadInFull(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	const n = 130_000
	const step = 15 * time.Second
	now := time.Now().UTC()
	events := make([]gatewaytest.HistoryEvent, n)
	for i := range events {
		events[i] = gatewaytest.HistoryEvent{
			Time: now.Add(-time.Duration(n-i) * step), Value: fmt.Sprintf("%d.5", i%40), DPTAtCapture: "9.001", GA: "2/1/1",
		}
	}
	gw.SetHistory(id, events)
	s, _ := newService(t, gw)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	snap := s.Read(ctx, Query{ID: id, DPT: "9.001", Range: Range{Preset: LastMonth}}, false)
	if !snap.Complete || snap.Err != nil || snap.Events.Len() != n {
		t.Fatalf("complete %v, err %v, events %d", snap.Complete, snap.Err, snap.Events.Len())
	}
	if got := gw.Count(route(id)); got != 130 {
		t.Errorf("requests = %d, want 130 pages of 1000", got)
	}
	if !snap.Plot.Reduced || snap.Plot.Count != n || len(snap.Plot.Slices) == 0 || len(snap.Plot.Slices) > ChartSlices || snap.Summary.Total != n {
		t.Errorf("plot: reduced %v, count %d, slices %d, total %d", snap.Plot.Reduced, snap.Plot.Count, len(snap.Plot.Slices), snap.Summary.Total)
	}
	first, last := snap.Events.At(0), snap.Events.At(n-1)
	if string(first.Value) != `"0.5"` || string(last.Value) != fmt.Sprintf(`"%d.5"`, (n-1)%40) || first.GA != "2/1/1" || last.DPTAtCapture != "9.001" {
		t.Errorf("first %+v, last %+v", first, last)
	}
}

func TestEachRangeHasItsOwnHistory(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	now := time.Now().UTC()
	gw.SetHistory(id, []gatewaytest.HistoryEvent{
		{Time: now.Add(-3 * time.Hour), Value: "1.5", GA: "2/1/1"},
		{Time: now.Add(-3 * 24 * time.Hour), Value: "2.5", GA: "2/1/1"},
		{Time: now.Add(-20 * 24 * time.Hour), Value: "3.5", GA: "2/1/1"},
	})
	s, _ := newService(t, gw)
	read := func(r Range) Snapshot {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return s.Read(ctx, Query{ID: id, DPT: "9.001", Range: r}, false)
	}

	if got := read(Range{}).Events.Len(); got != 1 {
		t.Errorf("24 hours: %d events, want 1", got)
	}
	week := read(Range{Preset: Last7Days})
	if week.Events.Len() != 2 || week.End.Sub(week.Start) < 7*24*time.Hour-time.Hour {
		t.Errorf("7 days: %d events, %v to %v", week.Events.Len(), week.Start, week.End)
	}
	if got := read(Range{Preset: LastMonth}).Events.Len(); got != 3 {
		t.Errorf("1 month: %d events, want 3", got)
	}
	from := now.Add(-4 * 24 * time.Hour).Truncate(time.Millisecond)
	custom := read(Range{Preset: Custom, Start: from, End: from.Add(2 * 24 * time.Hour)})
	if custom.Events.Len() != 1 || !custom.Start.Equal(from) || !custom.End.Equal(from.Add(48*time.Hour)) || !custom.Complete {
		t.Errorf("custom: %d events, %v to %v", custom.Events.Len(), custom.Start, custom.End)
	}

	// Four ranges, four requests, and each is cached on its own.
	if got := gw.Count(route(id)); got != 4 {
		t.Errorf("requests = %d, want 4", got)
	}
	read(Range{Preset: Last7Days})
	if got := gw.Count(route(id)); got != 4 {
		t.Errorf("a second read of 7 days asked again: %d requests", got)
	}
}

func TestARangeThatIsTooLongIsNotRead(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	s, _ := newService(t, gw)
	end := time.Now().UTC().Truncate(time.Second)
	snap := s.Read(context.Background(), Query{ID: id, Range: Range{Preset: Custom, Start: end.Add(-40 * 24 * time.Hour), End: end}}, false)
	var rangeErr *RangeError
	if !errors.As(snap.Err, &rangeErr) || snap.Pending || gw.Count(route(id)) != 0 {
		t.Errorf("err %v, pending %v, %d requests", snap.Err, snap.Pending, gw.Count(route(id)))
	}
}

func TestAHistoryThatTookLongOrIsOverIsKeptLonger(t *testing.T) {
	s := New(nil, Config{TTL: time.Minute})
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		r    Range
		end  time.Time
		took time.Duration
		want time.Duration
	}{
		{"quick", Range{}, now, time.Second, time.Minute},
		{"slow reads wait ten times as long", Range{Preset: LastMonth}, now, 30 * time.Second, 5 * time.Minute},
		{"a range that is over", Range{Preset: Custom}, now.Add(-time.Hour), time.Second, closedTTL},
		{"a range that is not over", Range{Preset: Custom}, now.Add(time.Hour), time.Second, time.Minute},
	}
	for _, tt := range tests {
		if got := s.keepFor(tt.r, tt.end, now, tt.took); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestTheCacheKeepsFewEventsInTotal(t *testing.T) {
	s := New(&stub{}, Config{})
	s.entries["old"] = &entry{used: time.Unix(1, 0), good: &result{events: &Series{rows: make([]row, maxTotalEvents-10)}}}
	s.mu.Lock()
	e := s.entry("new")
	e.good = &result{events: &Series{rows: make([]row, 20)}}
	s.entry("new")
	_, kept := s.entries["old"]
	s.mu.Unlock()
	if kept {
		t.Error("the history that took the memory was kept")
	}
}

// gated is a gateway whose requests wait until they are let through, and
// that counts how many run at once.
type gated struct {
	release chan struct{}
	mu      sync.Mutex
	active  int
	peak    int
}

func (g *gated) GetCollection(ctx context.Context, _ string, _ url.Values) (*gateway.Collection, error) {
	g.mu.Lock()
	g.active++
	g.peak = max(g.peak, g.active)
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.active--
		g.mu.Unlock()
	}()
	select {
	case <-g.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &gateway.Collection{Meta: json.RawMessage(meta("2026-12-18T07:00:00.000000Z", ""))}, nil
}

func TestAtMostTwoHistoriesAreReadAtATime(t *testing.T) {
	g := &gated{release: make(chan struct{})}
	s := New(g, Config{})
	short := func(id string) Snapshot {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		return s.Read(ctx, Query{ID: id, DPT: "9.001"}, false)
	}
	var snaps []Snapshot
	for _, id := range []string{"a", "b", "c", "d"} {
		snaps = append(snaps, short(id))
	}
	g.mu.Lock()
	active := g.active
	g.mu.Unlock()
	if active != maxScans {
		t.Errorf("%d reads run, want %d", active, maxScans)
	}
	if !snaps[3].Scanning || !snaps[3].Queued || snaps[0].Queued {
		t.Errorf("snapshots: first %+v, last %+v; want the last one queued", snaps[0], snaps[3])
	}

	close(g.release)
	for _, id := range []string{"a", "b", "c", "d"} {
		if snap := recent(t, s, id, false); !snap.Complete {
			t.Errorf("%s: %+v, want complete once a slot was free", id, snap)
		}
	}
	if g.peak > maxScans {
		t.Errorf("up to %d reads ran at once, want at most %d", g.peak, maxScans)
	}
}

func TestAFinishedReadMakesRoomInTheCache(t *testing.T) {
	src := &stub{pages: []page{{events: []gateway.Resource{resource("e1", "2026-12-18T06:00:00Z", "1")}, meta: meta("2026-12-18T07:00:00.000000Z", "")}}}
	s := New(src, Config{})
	// Exactly at the limit: nothing to drop when the new read starts.
	s.entries["old"] = &entry{used: time.Unix(1, 0), good: &result{events: &Series{rows: make([]row, maxTotalEvents)}}}
	recent(t, s, "new", false)
	s.mu.Lock()
	_, kept := s.entries["old"]
	s.mu.Unlock()
	if kept {
		t.Error("the cache holds more events than its limit after the read")
	}
}

func TestMaxEventsCannotBeRaisedAboveTheCap(t *testing.T) {
	s := New(&stub{}, Config{MaxEvents: 5 * MaxEvents})
	if s.maxEvents != MaxEvents || s.maxPages != MaxEvents+1 {
		t.Errorf("maxEvents %d, maxPages %d", s.maxEvents, s.maxPages)
	}

}

func TestASeriesRejectsTimesItCannotHold(t *testing.T) {
	var s Series
	for _, at := range []time.Time{time.Date(1600, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2300, 1, 1, 0, 0, 0, 0, time.UTC)} {
		if err := s.add(Event{Time: at}); err == nil {
			t.Errorf("%s was added", at)
		}
	}
	if s.Len() != 0 {
		t.Errorf("%d rows", s.Len())
	}
}

// A gateway may send short pages: up to the event cap, a history is still
// read in full however small its pages are.
func TestShortPagesAreReadUpToTheEventCap(t *testing.T) {
	const asOf = "2026-12-18T07:00:00.000000Z"
	var pages []page
	for i := range 10 {
		next := fmt.Sprintf("c%d", i+1)
		if i == 9 {
			next = ""
		}
		stamp := time.Date(2026, 12, 18, 6, 0, i, 0, time.UTC).Format(time.RFC3339)
		pages = append(pages, page{events: []gateway.Resource{resource(fmt.Sprintf("e%d", i), stamp, "1")}, meta: meta(asOf, next)})
	}
	snap := stubbedWith(t, Config{MaxEvents: 10}, pages...)
	if !snap.Complete || snap.Events.Len() != 10 {
		t.Errorf("snapshot = complete %v, %d events, err %v; want all 10", snap.Complete, snap.Events.Len(), snap.Err)
	}
}

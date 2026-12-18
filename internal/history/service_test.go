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
	return s.Recent(ctx, id, force)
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
	if !snap.Complete || snap.Err != nil || snap.Pending || snap.Scanning || len(snap.Events) != 2500 {
		t.Fatalf("snapshot: complete %v err %v pending %v events %d", snap.Complete, snap.Err, snap.Pending, len(snap.Events))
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
	for i := 1; i < len(snap.Events); i++ {
		if snap.Events[i].Time.Before(snap.Events[i-1].Time) {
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
	if snap := recent(t, s, id, false); len(snap.Events) != 1 || !snap.Complete {
		t.Errorf("events = %d, complete %v", len(snap.Events), snap.Complete)
	}
}

func TestEmptyHistoryIsCompleteAndNotAnError(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	s, _ := newService(t, gw)

	snap := recent(t, s, id, false)
	if !snap.Complete || snap.Err != nil || len(snap.Events) != 0 || snap.Pending {
		t.Errorf("snapshot: complete %v err %v events %d pending %v", snap.Complete, snap.Err, len(snap.Events), snap.Pending)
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
	if len(snap.Events) != 1000 {
		t.Errorf("events = %d, want the 1000 of the first page", len(snap.Events))
	}
}

func TestFailureWithoutAnyPage(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	gw.Always(route(id), gatewaytest.Respond(500))
	s, _ := newService(t, gw)

	snap := recent(t, s, id, false)
	if snap.Complete || snap.Err == nil || len(snap.Events) != 0 || snap.Pending {
		t.Errorf("snapshot: complete %v err %v events %d pending %v", snap.Complete, snap.Err, len(snap.Events), snap.Pending)
	}
}

func TestAnOlderCompleteHistoryIsKeptAfterAFailedRefresh(t *testing.T) {
	gw := gatewaytest.New(t)
	id := gw.DatapointIDs()[0]
	gw.SetHistory(id, storedEvents(30))
	s, clk := newService(t, gw)
	if snap := recent(t, s, id, false); !snap.Complete || len(snap.Events) != 30 {
		t.Fatalf("first read: %+v", snap.Err)
	}

	gw.Always(route(id), gatewaytest.Respond(500))
	clk.advance(2 * time.Minute)
	snap := recent(t, s, id, false)
	if !snap.Complete || len(snap.Events) != 30 || snap.Err == nil {
		t.Errorf("complete %v, events %d, err %v: the older history must stay, marked with the error", snap.Complete, len(snap.Events), snap.Err)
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
			if snap := recent(t, s, id, false); !snap.Complete || len(snap.Events) != 10 {
				t.Errorf("snapshot: complete %v events %d", snap.Complete, len(snap.Events))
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
	snap := s.Recent(ctx, id, false)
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
}

type page struct {
	events []gateway.Resource
	// meta is the top-level meta member.
	meta string
}

func (s *stub) GetCollection(_ context.Context, _ string, query url.Values) (*gateway.Collection, error) {
	s.calls = append(s.calls, query)
	n := len(s.calls) - 1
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
	s := New(&stub{pages: pages}, Config{})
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
	events := make([]gateway.Resource, 0, MaxEvents+1)
	for i := 0; i <= MaxEvents; i++ {
		events = append(events, resource(strconv.Itoa(i), "2026-12-18T06:00:00Z", `1`))
	}
	snap := stubbed(t, page{events, meta("2026-12-18T07:00:00.000000Z", "")})
	if snap.Complete || !errors.Is(snap.Err, ErrTooMany) || len(snap.Events) != MaxEvents {
		t.Errorf("complete %v, err %v, events %d", snap.Complete, snap.Err, len(snap.Events))
	}

	snap = stubbed(t, page{events[:MaxEvents], meta("2026-12-18T07:00:00.000000Z", "")})
	if !snap.Complete || snap.Err != nil || len(snap.Events) != MaxEvents {
		t.Errorf("exactly the limit: complete %v, err %v, events %d", snap.Complete, snap.Err, len(snap.Events))
	}
}

func TestAMissingAsOfIsZero(t *testing.T) {
	snap := stubbed(t, page{[]gateway.Resource{resource("a", "2026-12-18T06:00:00Z", `1`)}, `{"page":{"nextCursor":null}}`})
	if !snap.Complete || !snap.AsOf.IsZero() || len(snap.Events) != 1 {
		t.Errorf("complete %v asOf %v events %d", snap.Complete, snap.AsOf, len(snap.Events))
	}
}

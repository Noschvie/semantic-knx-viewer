// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package datapoints

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

const listRoute = "GET /api/v2/datapoints"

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
	clk := &clock{t: time.Date(2026, 12, 18, 7, 0, 0, 0, time.UTC)}
	return New(client, Config{TTL: time.Minute, Now: clk.now, Logger: logger}), clk
}

func snapshot(t *testing.T, s *Service, force bool) Snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.Snapshot(ctx, force)
}

func TestScanReadsAllPages(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithDatapoints(2500))
	s, _ := newService(t, gw)

	snap := snapshot(t, s, false)
	if !snap.Complete || snap.Err != nil || snap.Pending || snap.Scanning {
		t.Fatalf("snapshot = %+v", snap)
	}
	if len(snap.Items) != 2500 || snap.Total != 2500 {
		t.Errorf("items = %d, total = %d", len(snap.Items), snap.Total)
	}
	if n := gw.Count(listRoute); n != 3 {
		t.Errorf("list requests = %d, want 3 pages of 1000", n)
	}
	for i := 1; i < len(snap.Items); i++ {
		if less(snap.Items[i], snap.Items[i-1]) {
			t.Fatal("items are not sorted by name")
		}
	}
}

func TestSearchFindsMatchBeyondTheFirstGatewayPage(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithDatapoints(2500))
	s, _ := newService(t, gw)
	snap := snapshot(t, s, false)

	page := snap.Search("KITCHEN temperature 1998", 1)
	if page.Matches != 1 || len(page.Items) != 1 || page.Items[0].Name() != "Kitchen temperature 1998" {
		t.Fatalf("page = %+v", page)
	}
	if got := snap.Search("2/0/1", 1); got.Matches == 0 || got.Items[0].GA != "2/0/1" {
		t.Errorf("search by group address: %+v", got)
	}
	if got := snap.Search("  16.000 ", 1); got.Matches == 0 {
		t.Error("search by DPT finds nothing")
	}
	if got := snap.Search("0C2F3E1A", 1); got.Matches != 1 || got.Items[0].Name() != "Living room light" {
		t.Errorf("search by resource ID: %+v", got)
	}
	if got := snap.Search("no such datapoint", 1); got.Matches != 0 || got.Pages != 1 || got.First != 0 || got.Last != 0 {
		t.Errorf("no match: %+v", got)
	}
}

func TestPaging(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithDatapoints(101))
	s, _ := newService(t, gw)
	snap := snapshot(t, s, false)

	first := snap.Search("", 1)
	if len(first.Items) != PageSize || first.Pages != 3 || first.Matches != 101 || first.First != 1 || first.Last != 50 {
		t.Errorf("first page: %+v", first)
	}
	last := snap.Search("", 3)
	if len(last.Items) != 1 || last.First != 101 || last.Last != 101 {
		t.Errorf("last page: %d items, %d–%d", len(last.Items), last.First, last.Last)
	}
	if beyond := snap.Search("", 99); beyond.Number != 3 {
		t.Errorf("page beyond the end is %d, want 3", beyond.Number)
	}
	if before := snap.Search("", -4); before.Number != 1 {
		t.Errorf("page before the start is %d, want 1", before.Number)
	}
	if without := snap.Search("garage door status", 1); without.Matches == 0 || without.Items[0].HasValue() {
		t.Errorf("the datapoint without state shows a value: %+v", without)
	}
}

func TestFailureMidScanIsIncomplete(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithDatapoints(2500))
	gw.Script(listRoute, gatewaytest.Step{}, gatewaytest.Respond(500))
	s, _ := newService(t, gw)

	snap := snapshot(t, s, false)
	if snap.Complete || snap.Err == nil {
		t.Fatalf("snapshot = %+v", snap)
	}
	if len(snap.Items) != 1000 || snap.Total != 2500 {
		t.Errorf("read %d of %d", len(snap.Items), snap.Total)
	}
	if strings.Contains(snap.Err.Error(), "SQLITE") || strings.Contains(snap.Err.Error(), "event-store") {
		t.Errorf("gateway details leak: %v", snap.Err)
	}
}

func TestFailureWithoutAnyPage(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Always(listRoute, gatewaytest.Respond(503))
	s, _ := newService(t, gw)

	snap := snapshot(t, s, false)
	if snap.Complete || snap.Err == nil || len(snap.Items) != 0 || snap.Pending {
		t.Errorf("snapshot = %+v", snap)
	}
}

func TestOlderListSurvivesAFailedRefresh(t *testing.T) {
	gw := gatewaytest.New(t)
	s, clk := newService(t, gw)
	if first := snapshot(t, s, false); !first.Complete || len(first.Items) != 7 {
		t.Fatalf("first = %+v", first)
	}

	gw.Always(listRoute, gatewaytest.Respond(500))
	clk.advance(2 * time.Minute)
	snap := snapshot(t, s, false)
	if !snap.Complete || snap.Err == nil || len(snap.Items) != 7 {
		t.Fatalf("snapshot after failure = %+v", snap)
	}
	if !snap.Fetched.Equal(time.Date(2026, 12, 18, 7, 0, 0, 0, time.UTC)) {
		t.Errorf("Fetched = %v, want the time of the good list", snap.Fetched)
	}

	gw.Reset()
	clk.advance(time.Minute)
	if again := snapshot(t, s, false); again.Err != nil || !again.Complete {
		t.Errorf("recovered = %+v", again)
	}
}

func TestCacheAndForce(t *testing.T) {
	gw := gatewaytest.New(t)
	s, clk := newService(t, gw)
	snapshot(t, s, false)
	snapshot(t, s, false)
	if n := gw.Count(listRoute); n != 1 {
		t.Fatalf("requests within the TTL = %d", n)
	}
	clk.advance(time.Second)
	snapshot(t, s, true)
	if n := gw.Count(listRoute); n != 1 {
		t.Errorf("a forced reload beyond the minimum age: %d requests", n)
	}
	clk.advance(10 * time.Second)
	snapshot(t, s, true)
	if n := gw.Count(listRoute); n != 2 {
		t.Errorf("forced reload: %d requests, want 2", n)
	}
}

func TestConcurrentReadersShareOneScan(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithDatapoints(50))
	gw.Script(listRoute, gatewaytest.Slow(300*time.Millisecond))
	s, _ := newService(t, gw)

	// All readers start together, while the one scan is still running.
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if snap := snapshot(t, s, false); !snap.Complete {
				t.Errorf("snapshot = %+v", snap)
			}
		}()
	}
	close(start)
	wg.Wait()
	if n := gw.Count(listRoute); n != 1 {
		t.Errorf("list requests = %d, want 1", n)
	}
}

func TestSlowFirstScanIsPendingAndContinues(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Script(listRoute, gatewaytest.Slow(500*time.Millisecond))
	s, _ := newService(t, gw)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	snap := s.Snapshot(ctx, false)
	if !snap.Pending || !snap.Scanning || snap.Complete {
		t.Fatalf("snapshot = %+v", snap)
	}
	if later := snapshot(t, s, false); !later.Complete || len(later.Items) != 7 {
		t.Errorf("after the scan: %+v", later)
	}
	if n := gw.Count(listRoute); n != 1 {
		t.Errorf("list requests = %d, want 1: the first scan must continue, not start over", n)
	}
}

type fixedSource struct {
	ids   []string
	total int
}

func (f fixedSource) EachPage(_ context.Context, _ string, _ url.Values, _ int, fn func(*gateway.Collection) error) error {
	col := &gateway.Collection{Page: &gateway.CollectionMeta{Size: 1000, Total: f.total}}
	for _, id := range f.ids {
		col.Data = append(col.Data, gateway.Resource{ID: id})
	}
	return fn(col)
}

func (fixedSource) GetResource(context.Context, string, url.Values) (*gateway.Document, error) {
	return nil, errors.New("unused")
}

func TestChangedSetIsIncomplete(t *testing.T) {
	for name, src := range map[string]fixedSource{
		"duplicates":      {ids: []string{"a", "b", "a"}, total: 3},
		"fewer than told": {ids: []string{"a", "b"}, total: 3},
	} {
		t.Run(name, func(t *testing.T) {
			snap := snapshot(t, New(src, Config{}), false)
			if snap.Complete || !errors.Is(snap.Err, ErrChanged) {
				t.Errorf("snapshot = %+v", snap)
			}
		})
	}
}

// pagedSource delivers pages whose announced totals may differ.
type pagedSource struct {
	pages  [][]string
	totals []int
}

func (p pagedSource) EachPage(_ context.Context, _ string, _ url.Values, _ int, fn func(*gateway.Collection) error) error {
	for i, ids := range p.pages {
		col := &gateway.Collection{Page: &gateway.CollectionMeta{Number: i, Size: 2, Total: p.totals[i]}}
		for _, id := range ids {
			col.Data = append(col.Data, gateway.Resource{ID: id})
		}
		if err := fn(col); err != nil {
			return err
		}
	}
	return nil
}

func (pagedSource) GetResource(context.Context, string, url.Values) (*gateway.Document, error) {
	return nil, errors.New("unused")
}

// One datapoint removed after the first page and another added before the
// last: the count matches the final total, but the totals differ.
func TestTotalChangingBetweenPagesIsIncomplete(t *testing.T) {
	src := pagedSource{pages: [][]string{{"a", "b"}, {"d", "e"}}, totals: []int{5, 4}}
	snap := snapshot(t, New(src, Config{}), false)
	if snap.Complete || !errors.Is(snap.Err, ErrChanged) {
		t.Errorf("snapshot = %+v, want incomplete (ErrChanged)", snap)
	}
}

func TestWithoutGateway(t *testing.T) {
	s := New(nil, Config{})
	if snap := snapshot(t, s, false); snap.Complete || !errors.Is(snap.Err, ErrNotConfigured) {
		t.Errorf("snapshot = %+v", snap)
	}
	if _, _, err := s.Get(context.Background(), "x"); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("Get err = %v", err)
	}
}

func TestGet(t *testing.T) {
	gw := gatewaytest.New(t)
	s, _ := newService(t, gw)
	ctx := context.Background()

	dp, fetched, err := s.Get(ctx, "2e4b5a3c-9d86-4f20-9c73-5b8cae3f4d03")
	if err != nil || dp.Name() != "Kitchen temperature" || dp.Display().Text != "21.4\u00a0°C" || fetched.IsZero() {
		t.Errorf("Get = %+v, %v, %v", dp, fetched, err)
	}
	for _, id := range []string{"no-such-id", "", strings.Repeat("x", 300)} {
		if _, _, err := s.Get(ctx, id); gateway.KindOf(err) != gateway.KindNotFound {
			t.Errorf("Get(%.10q) kind = %v, want not found", id, gateway.KindOf(err))
		}
	}
}

func TestDecodeIsLenient(t *testing.T) {
	res := gateway.Resource{
		ID:         "x",
		Attributes: []byte(`{"title":42,"readable":"yes","datapointType":"not a list","timestamp":"yesterday","value":"1"}`),
		Meta:       []byte(`{"ga":["1/1/1"],"dpt":"1.001","hasCurrentState":true}`),
	}
	dp := decode(res)
	if dp.ID != "x" || dp.Name() != "x" || dp.GA != "" || dp.DPT != "1.001" || dp.Readable != nil || !dp.Timestamp.IsZero() {
		t.Errorf("decode = %+v", dp)
	}
	if !dp.HasValue() {
		t.Error("value is lost")
	}
}

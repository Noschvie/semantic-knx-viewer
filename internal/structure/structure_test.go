// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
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
	clk := &clock{t: time.Date(2026, 12, 22, 7, 0, 0, 0, time.UTC)}
	return New(client, Config{TTL: time.Minute, Now: clk.now, Logger: logger}), clk
}

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestEachSetReadsItsCollection(t *testing.T) {
	gw := gatewaytest.New(t)
	s, _ := newService(t, gw)

	tests := []struct {
		name  string
		read  func() Snapshot[Entry]
		route string
		want  int
		first string
	}{
		{"devices", func() Snapshot[Entry] { return s.Devices(ctx(t), false) }, "GET /api/v2/devices", gatewaytest.DeviceCount, "Dimmaktor 1"},
		{"locations", func() Snapshot[Entry] { return s.Locations(ctx(t), false) }, "GET /api/v2/locations", gatewaytest.LocationCount, "Bad"},
		{"functions", func() Snapshot[Entry] { return s.Functions(ctx(t), false) }, "GET /api/v2/functions", gatewaytest.FunctionCount, "Etage"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap := tt.read()
			if !snap.Complete || snap.Err != nil || snap.Pending || snap.Scanning {
				t.Fatalf("snapshot = %+v", snap)
			}
			if len(snap.Items) != tt.want || snap.Total != tt.want {
				t.Errorf("items = %d, total = %d, want %d", len(snap.Items), snap.Total, tt.want)
			}
			if got := snap.Items[0].Name(); got != tt.first {
				t.Errorf("first item = %q, want %q (sorted by name; devices by address)", got, tt.first)
			}
			if n := gw.Count(tt.route); n != 1 {
				t.Errorf("requests = %d, want 1", n)
			}
		})
	}
}

func TestDecodeToleratesOddMembers(t *testing.T) {
	e := decodeEntry(gateway.Resource{
		ID:         "x",
		Attributes: []byte(`{"title":42}`),
		Meta:       []byte(`{"internalId":"DI-1"}`),
	})
	if e.Title != "" || e.Name() != "DI-1" {
		t.Errorf("entry = %+v", e)
	}
	if e := decodeEntry(gateway.Resource{ID: "only-id"}); e.Name() != "only-id" {
		t.Errorf("entry = %+v", e)
	}
	if e := decodeEntry(gateway.Resource{ID: "x", Attributes: []byte("{\"title\":\"a\\nb\"}")}); e.Title != "a b" {
		t.Errorf("control characters stay: %q", e.Title)
	}
}

func TestSameNamesKeepApart(t *testing.T) {
	gw := gatewaytest.New(t)
	s, _ := newService(t, gw)
	snap := s.Locations(ctx(t), false)
	ids := map[string]bool{}
	bad := 0
	for _, l := range snap.Items {
		ids[l.ID] = true
		if l.Title == "Bad" {
			bad++
		}
	}
	if bad != 2 || len(ids) != gatewaytest.LocationCount {
		t.Errorf("two rooms named Bad expected, got %d; %d distinct IDs", bad, len(ids))
	}
}

func TestFailureWithoutAnyPage(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Always("GET /api/v2/devices", gatewaytest.Respond(503))
	s, _ := newService(t, gw)

	snap := s.Devices(ctx(t), false)
	if snap.Complete || snap.Err == nil || len(snap.Items) != 0 || snap.Pending {
		t.Errorf("snapshot = %+v", snap)
	}
	// the other sets are not affected
	if other := s.Functions(ctx(t), false); !other.Complete {
		t.Errorf("functions = %+v", other)
	}
}

func TestOlderSetSurvivesAFailedRefresh(t *testing.T) {
	gw := gatewaytest.New(t)
	s, clk := newService(t, gw)
	if first := s.Functions(ctx(t), false); !first.Complete {
		t.Fatalf("first = %+v", first)
	}

	gw.Always("GET /api/v2/functions", gatewaytest.Respond(500))
	clk.advance(2 * time.Minute)
	snap := s.Functions(ctx(t), false)
	if !snap.Complete || snap.Err == nil || len(snap.Items) != gatewaytest.FunctionCount {
		t.Fatalf("snapshot after failure = %+v", snap)
	}
	if !snap.Fetched.Equal(time.Date(2026, 12, 22, 7, 0, 0, 0, time.UTC)) {
		t.Errorf("Fetched = %v, want the time of the good set", snap.Fetched)
	}
}

func TestCacheAndForce(t *testing.T) {
	gw := gatewaytest.New(t)
	s, clk := newService(t, gw)
	const route = "GET /api/v2/devices"
	s.Devices(ctx(t), false)
	s.Devices(ctx(t), false)
	if n := gw.Count(route); n != 1 {
		t.Fatalf("requests within the TTL = %d", n)
	}
	clk.advance(time.Second)
	s.Devices(ctx(t), true)
	if n := gw.Count(route); n != 1 {
		t.Errorf("a forced reload below the minimum age: %d requests", n)
	}
	clk.advance(10 * time.Second)
	s.Devices(ctx(t), true)
	if n := gw.Count(route); n != 2 {
		t.Errorf("forced reload: %d requests, want 2", n)
	}
}

func TestConcurrentReadersShareOneScan(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Script("GET /api/v2/locations", gatewaytest.Slow(300*time.Millisecond))
	s, _ := newService(t, gw)

	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if snap := s.Locations(ctx(t), false); !snap.Complete {
				t.Errorf("snapshot = %+v", snap)
			}
		}()
	}
	close(start)
	wg.Wait()
	if n := gw.Count("GET /api/v2/locations"); n != 1 {
		t.Errorf("requests = %d, want 1", n)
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

func (f fixedSource) GetResource(context.Context, string, url.Values) (*gateway.Document, error) {
	return nil, errors.New("not used")
}

func (f fixedSource) GetJSON(context.Context, string, url.Values, any) error {
	return errors.New("not used")
}

func TestChangedSetIsIncomplete(t *testing.T) {
	for name, src := range map[string]fixedSource{
		"duplicates":      {ids: []string{"a", "b", "a"}, total: 3},
		"fewer than told": {ids: []string{"a", "b"}, total: 3},
	} {
		t.Run(name, func(t *testing.T) {
			snap := New(src, Config{}).Devices(ctx(t), false)
			if snap.Complete || !errors.Is(snap.Err, ErrChanged) {
				t.Errorf("snapshot = %+v", snap)
			}
		})
	}
}

func TestWithoutGateway(t *testing.T) {
	snap := New(nil, Config{}).Locations(ctx(t), false)
	if snap.Complete || !errors.Is(snap.Err, ErrNotConfigured) {
		t.Errorf("snapshot = %+v", snap)
	}
}

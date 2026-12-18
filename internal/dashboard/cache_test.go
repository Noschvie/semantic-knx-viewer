// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboard

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// gatedFetch blocks each retrieval until its key is released and counts the
// retrievals per key.
type gatedFetch struct {
	mu      sync.Mutex
	key     string
	calls   map[string]int
	release map[string]chan struct{}
}

func newGatedFetch(keys ...string) *gatedFetch {
	g := &gatedFetch{calls: map[string]int{}, release: map[string]chan struct{}{}}
	for _, k := range keys {
		g.release[k] = make(chan struct{})
	}
	return g
}

func (g *gatedFetch) setKey(k string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.key = k
}

func (g *gatedFetch) count(k string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls[k]
}

func (g *gatedFetch) fetch(ctx context.Context) (string, error) {
	g.mu.Lock()
	k := g.key
	g.calls[k]++
	gate := g.release[k]
	g.mu.Unlock()
	select {
	case <-gate:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return "value for " + k, nil
}

// getAsync runs cell.get in the background; the result arrives on the channel.
func getAsync(c *cell[string], key string) <-chan Metric[string] {
	out := make(chan Metric[string], 1)
	go func() { out <- c.get(context.Background(), key, false) }()
	return out
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
	}
}

func receive(t *testing.T, what string, ch <-chan Metric[string]) Metric[string] {
	t.Helper()
	select {
	case m := <-ch:
		return m
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		return Metric[string]{}
	}
}

// A retrieval for an older key (yesterday) must not answer a request for the
// new key, and when it ends while the new key's retrieval still runs, it must
// not end the bookkeeping of that retrieval: callers keep sharing it.
func TestCellStartsANewRetrievalForANewKey(t *testing.T) {
	const yesterday, today = "2026-06-15", "2026-06-16"
	c := newClock(t, "2026-06-15T21:59:00Z")
	g := newGatedFetch(yesterday, today)
	// Unblock whatever is still waiting when the test fails early.
	t.Cleanup(func() {
		for _, ch := range g.release {
			select {
			case <-ch:
			default:
				close(ch)
			}
		}
	})
	cell := &cell[string]{clock: c.Now, ttl: time.Minute, minForce: time.Second, errTTL: errorTTL, fetch: g.fetch}

	g.setKey(yesterday)
	old := getAsync(cell, yesterday)
	waitFor(t, "yesterday's retrieval started", func() bool { return g.count(yesterday) == 1 })

	// After midnight, while yesterday's retrieval still hangs.
	g.setKey(today)
	first := getAsync(cell, today)
	waitFor(t, "today's retrieval started", func() bool { return g.count(today) == 1 })

	// Yesterday's retrieval ends first, today's still runs.
	close(g.release[yesterday])
	receive(t, "yesterday's caller", old)

	// Another caller for today shares the running retrieval.
	second := getAsync(cell, today)
	time.Sleep(50 * time.Millisecond)
	if got := g.count(today); got != 1 {
		t.Fatalf("today retrieved %d times, want 1: the old retrieval ended the new one's bookkeeping", got)
	}

	close(g.release[today])
	for _, ch := range []<-chan Metric[string]{first, second} {
		if m := receive(t, "today's callers", ch); !m.OK() || m.Value != "value for "+today {
			t.Errorf("today = %+v, want its own value", m)
		}
	}
}

// scripted is a fetch whose answers the test sets: it blocks while gate is
// set and fails while err is set; it counts its calls.
type scripted struct {
	mu    sync.Mutex
	calls int
	value int
	err   error
	gate  chan struct{}
}

func (s *scripted) fetch(ctx context.Context) (int, error) {
	s.mu.Lock()
	s.calls++
	s.value++
	value, err, gate := s.value, s.err, s.gate
	s.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	return value, err
}

func (s *scripted) set(f func(*scripted)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s)
}

func (s *scripted) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func scriptedCell(c *clock, s *scripted) *cell[int] {
	return &cell[int]{clock: c.Now, ttl: time.Minute, minForce: time.Second, errTTL: 10 * time.Second, fetch: s.fetch}
}

func TestCellRefreshesInTheBackgroundBeforeTheValueExpires(t *testing.T) {
	c := newClock(t, "2026-06-15T10:00:00Z")
	src := &scripted{}
	cell := scriptedCell(c, src)
	if m := cell.get(context.Background(), "", false); m.Value != 1 {
		t.Fatalf("first read = %+v", m)
	}

	// 47s of 60s: below the refresh point, nothing happens.
	c.Advance(47 * time.Second)
	cell.get(context.Background(), "", false)
	if src.count() != 1 {
		t.Fatalf("%d retrievals before the refresh point, want 1", src.count())
	}

	// 48s: the reads get the cached value at once, even while the refresh
	// hangs, and all of them share one refresh.
	release := make(chan struct{})
	src.set(func(s *scripted) { s.gate = release })
	c.Advance(time.Second)
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if m := cell.get(ctx, "", false); !m.OK() || m.Value != 1 {
				t.Errorf("read during the refresh = %+v, want the cached value", m)
			}
		}()
	}
	wg.Wait()
	// The refresh runs in its own goroutine and may count its call after the
	// reads returned.
	waitFor(t, "the background refresh", func() bool { return src.count() >= 2 })
	time.Sleep(20 * time.Millisecond)
	if src.count() != 2 {
		t.Fatalf("%d retrievals, want one refresh", src.count())
	}

	close(release)
	waitFor(t, "the refreshed value", func() bool { return cell.get(context.Background(), "", false).Value == 2 })
}

func TestCellKeepsAValidValueWhenAnEarlyRefreshFails(t *testing.T) {
	c := newClock(t, "2026-06-15T10:00:00Z")
	src := &scripted{}
	cell := scriptedCell(c, src)
	cell.get(context.Background(), "", false)

	src.set(func(s *scripted) { s.err = errors.New("gateway: timeout") })
	c.Advance(50 * time.Second)
	cell.get(context.Background(), "", false)
	waitFor(t, "the failed refresh", func() bool { return src.count() == 2 })

	// Still within the TTL: the value stays, and no new refresh before errTTL.
	waitFor(t, "the refresh to settle", func() bool {
		cell.mu.Lock()
		defer cell.mu.Unlock()
		return cell.inflight == nil
	})
	c.Advance(5 * time.Second)
	if m := cell.get(context.Background(), "", false); !m.OK() || m.Value != 1 {
		t.Errorf("read after a failed early refresh = %+v, want the still valid value", m)
	}
	if src.count() != 2 {
		t.Errorf("%d retrievals, want no new refresh within errTTL", src.count())
	}

	// After the TTL the read fetches in the foreground and shows the failure.
	c.Advance(10 * time.Second)
	if m := cell.get(context.Background(), "", false); m.OK() || m.Err == nil || m.LastOK.IsZero() {
		t.Errorf("read after the TTL = %+v, want the failure with the last good time", m)
	}
}

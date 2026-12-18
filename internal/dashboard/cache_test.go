// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboard

import (
	"context"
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

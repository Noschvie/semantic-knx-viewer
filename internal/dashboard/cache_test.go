// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboard

import (
	"context"
	"sync"
	"testing"
	"time"
)

// A retrieval for an older key (yesterday) must not answer a request for the
// new key: the new key gets its own retrieval at once.
func TestCellStartsANewRetrievalForANewKey(t *testing.T) {
	c := newClock(t, "2026-06-15T21:59:00Z")
	release := make(chan struct{})
	var mu sync.Mutex
	var keys []string
	key := "2026-06-15"

	cell := &cell[string]{
		clock: c.Now, ttl: time.Minute, minForce: time.Second, errTTL: errorTTL,
		fetch: func(ctx context.Context) (string, error) {
			mu.Lock()
			k := key
			keys = append(keys, k)
			mu.Unlock()
			if k == "2026-06-15" {
				<-release // yesterday's retrieval hangs over midnight
			}
			return "value for " + k, nil
		},
	}

	old := make(chan Metric[string], 1)
	go func() { old <- cell.get(context.Background(), "2026-06-15", false) }()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		mu.Lock()
		started := len(keys) == 1
		mu.Unlock()
		if started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first retrieval never started")
		}
	}

	mu.Lock()
	key = "2026-06-16"
	mu.Unlock()
	got := cell.get(context.Background(), "2026-06-16", false)
	if !got.OK() || got.Value != "value for 2026-06-16" {
		t.Errorf("new day = %+v, want its own value", got)
	}

	close(release)
	<-old
	// The old retrieval finished last; it must neither replace the new value
	// nor end the bookkeeping of a retrieval still running.
	if again := cell.get(context.Background(), "2026-06-16", false); again.Value != "value for 2026-06-16" {
		t.Errorf("after the old retrieval = %+v", again)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(keys) != 2 {
		t.Errorf("retrievals = %v, want one per day", keys)
	}
}

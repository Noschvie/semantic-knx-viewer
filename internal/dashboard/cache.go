// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package dashboard holds the statistics and health that Overview, Service
// and the status bar show. All sessions share one cache, so the gateway is
// asked at most once per metric and cache period no matter how many pages are
// open (spec 4.1, D11, K15).
package dashboard

import (
	"context"
	"sync"
	"time"
)

const (
	// errorTTL is how long a failed retrieval is remembered. Without it every
	// page view would hit a gateway that is down.
	errorTTL = 10 * time.Second
	// errorTTLDaily is the same for the 31-day chart: its query is the most
	// expensive one, so a failing gateway is asked less often.
	errorTTLDaily = time.Minute
	// minForceAge and minForceErrAge limit manual retries: pressing "Refresh"
	// repeatedly must not turn into a stream of gateway requests.
	minForceAge    = 5 * time.Second
	minForceErrAge = 2 * time.Second
	// minForceDailyAge is longer for the 31-day chart, which reads the most.
	minForceDailyAge = time.Minute
	// fetchTimeout bounds one retrieval that runs detached from any request.
	fetchTimeout = 45 * time.Second
	// dailyAttemptTimeout is the least time one attempt of the 31-day request
	// gets, GATEWAY_TIMEOUT if that is longer: the gateway counts a month of
	// events for it, which can take longer than other requests after a start.
	dailyAttemptTimeout = 30 * time.Second
	// refreshShare is the part of its cache period after which a value is
	// refreshed in the background: the next read still gets it at once, and
	// the new one is usually there before the old one expires.
	refreshShare = 0.8
)

// dailyDeadline bounds one retrieval of the 31-day chart: its first attempt
// gets its full time, and fetchTimeout remains for the token and a retry.
func dailyDeadline(gatewayTimeout time.Duration) time.Duration {
	return max(gatewayTimeout, dailyAttemptTimeout) + fetchTimeout
}

// Metric is one cached measurement with the time it was retrieved.
type Metric[T any] struct {
	// Value is only meaningful when Err is nil and Fetched is not zero.
	Value T
	// Fetched is when Value was retrieved from the gateway.
	Fetched time.Time
	// Err is why the latest retrieval failed. A failed retrieval never serves
	// the older value, so a page cannot show stale numbers as current.
	Err error
	// LastOK is the time of the latest successful retrieval, kept to tell the
	// user how old the last known good data is.
	LastOK time.Time
	// Pending means there is nothing to show yet: the first retrieval is still
	// running.
	Pending bool
}

// OK reports whether Value can be shown.
func (m Metric[T]) OK() bool { return m.Err == nil && !m.Pending && !m.Fetched.IsZero() }

// cell caches one metric with a single-flight retrieval.
type cell[T any] struct {
	name  string
	clock func() time.Time
	ttl   time.Duration
	// minForce is the age below which a manual refresh is not sent on.
	minForce time.Duration
	// errTTL is how long a failure is served before asking again.
	errTTL time.Duration
	// deadline bounds one retrieval including its retries.
	deadline time.Duration
	fetch    func(ctx context.Context) (T, error)
	report   func(name string, err error)

	mu       sync.Mutex
	key      string
	value    T
	fetched  time.Time
	lastOK   time.Time
	err      error
	failedAt time.Time
	inflight *flight
	failing  bool
	// refreshFailedAt is when a background refresh failed while the value was
	// still valid; the next one waits errTTL.
	refreshFailedAt time.Time
}

// flight is one running retrieval and the key it is for. background marks a
// refresh of a value that is still valid.
type flight struct {
	key        string
	done       chan struct{}
	background bool
}

// get returns the cached metric, retrieving it first when it is older than
// the TTL. From refreshShare of the TTL on, a read starts a refresh in the
// background and still returns the cached value at once. key partitions the
// cache: a changed key (e.g. a new calendar day) drops the cached value. force
// skips the TTL, but not the minimum age. Waiting is bounded by ctx; the
// retrieval itself continues without it.
func (c *cell[T]) get(ctx context.Context, key string, force bool) Metric[T] {
	c.mu.Lock()
	if key != c.key {
		c.key = key
		var zero T
		c.value, c.fetched, c.lastOK, c.err, c.failedAt = zero, time.Time{}, time.Time{}, nil, time.Time{}
	}
	var wait chan struct{}
	if !c.fresh(force) {
		// A retrieval for an older key (yesterday's chart after midnight)
		// cannot answer this one: start a new one; the old one is discarded.
		if c.inflight == nil || c.inflight.key != key {
			c.inflight = &flight{key: key, done: make(chan struct{})}
			go c.run(c.inflight)
		}
		wait = c.inflight.done
	} else if c.inflight == nil && c.due() {
		c.inflight = &flight{key: key, done: make(chan struct{}), background: true}
		go c.run(c.inflight)
	}
	c.mu.Unlock()

	if wait != nil {
		select {
		case <-wait:
		case <-ctx.Done():
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.key != key {
		return Metric[T]{Pending: true}
	}
	m := Metric[T]{Err: c.err, LastOK: c.lastOK}
	if c.err == nil {
		m.Value, m.Fetched = c.value, c.fetched
	}
	// Nothing to show yet: the first retrieval is still running, or it was
	// for a previous key and is being repeated.
	m.Pending = c.err == nil && c.fetched.IsZero()
	return m
}

// fresh is called with c.mu held.
func (c *cell[T]) fresh(force bool) bool {
	now := c.clock()
	if c.err != nil {
		age := now.Sub(c.failedAt)
		if force {
			return age < minForceErrAge
		}
		return age < c.errTTL
	}
	if c.fetched.IsZero() {
		return false
	}
	age := now.Sub(c.fetched)
	if force {
		return age < c.minForce
	}
	return age < c.ttl
}

// due reports whether a valid value should be refreshed in the background:
// it has reached refreshShare of the TTL, and no background refresh failed
// within errTTL. It is called with c.mu held, for a fresh cell.
func (c *cell[T]) due() bool {
	if c.err != nil || c.fetched.IsZero() {
		return false
	}
	now := c.clock()
	refreshAfter := time.Duration(float64(c.ttl) * refreshShare)
	return now.Sub(c.fetched) >= refreshAfter && now.Sub(c.refreshFailedAt) >= c.errTTL
}

func (c *cell[T]) run(f *flight) {
	key := f.key
	deadline := c.deadline
	if deadline <= 0 {
		deadline = fetchTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	value, err := c.fetch(ctx)
	cancel()

	c.mu.Lock()
	if c.key == key {
		now := c.clock()
		switch {
		case err == nil:
			c.value, c.fetched, c.lastOK, c.err = value, now, now, nil
			c.refreshFailedAt = time.Time{}
		case f.background && !c.fetched.IsZero() && now.Sub(c.fetched) < c.ttl:
			// The value is still valid: keep serving it until it expires;
			// then a read fetches in the foreground and shows the failure.
			c.refreshFailedAt = now
		default:
			c.err, c.failedAt = err, now
		}
	}
	changed := c.key == key && (err != nil) != c.failing
	if c.key == key {
		c.failing = err != nil
	}
	if c.inflight == f {
		c.inflight = nil
	}
	c.mu.Unlock()
	close(f.done)

	if changed && c.report != nil {
		c.report(c.name, err)
	}
}

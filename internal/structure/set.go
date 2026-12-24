// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

const (
	defaultTTL = 5 * time.Minute
	// errTTL is how long a failed scan is remembered; without it every page
	// view would start a scan against a gateway that is down.
	errTTL = 10 * time.Second
	// minForceAge and minForceErrAge limit manual refreshes, as in datapoints.
	minForceAge    = 5 * time.Second
	minForceErrAge = 2 * time.Second
	// scanTimeout bounds one scan, which runs detached from any request.
	scanTimeout = 2 * time.Minute
	// refreshGrace is how long a view with an older set waits for the scan
	// that replaces it, before it shows the older set marked as updating.
	refreshGrace = time.Second
)

var (
	// ErrNotConfigured is the failure when no gateway is set up.
	ErrNotConfigured = dashboard.ErrNotConfigured
	// ErrChanged is the failure of a scan that read all pages but found the
	// set changed meanwhile (duplicates, or another count than announced).
	// The API gives no consistent snapshot, so the result is not complete.
	ErrChanged = errors.New("structure: the set changed while it was read")
)

// Source is the gateway as the structure needs it; *gateway.Client implements it.
type Source interface {
	EachPage(ctx context.Context, path string, query url.Values, pageSize int, fn func(*gateway.Collection) error) error
	GetResource(ctx context.Context, path string, query url.Values) (*gateway.Document, error)
	GetJSON(ctx context.Context, path string, query url.Values, out any) error
}

// Config tunes the Service.
type Config struct {
	// TTL is how long a complete scan is served to all sessions; five
	// minutes if zero.
	TTL time.Duration
	// Now is the clock; time.Now if nil.
	Now    func() time.Time
	Logger *slog.Logger
}

// Snapshot is a set as the latest scan delivered it.
type Snapshot[T any] struct {
	// Items are in the order of the set's sort function.
	Items []T
	// Complete means every page was read, so counts and "no matches" are
	// reliable. A snapshot that is not complete holds what was read until the
	// scan failed.
	Complete bool
	// Total is the number of resources the gateway announced.
	Total int
	// Fetched is when the scan that produced Items finished.
	Fetched time.Time
	// Err is why the latest scan failed. With Complete it means Items are an
	// older complete set that could not be refreshed.
	Err error
	// Scanning is true while a scan runs; Loaded and Expected show how far
	// it is (Expected is 0 until the first page arrived).
	Scanning         bool
	Loaded, Expected int
	// Pending means there is nothing to show yet: the first scan is running.
	Pending bool
}

// setSpec says what a Set reads and how it orders the result.
type setSpec[T any] struct {
	// name is the collection in log messages, path its route below the API.
	name, path string
	decode     func(gateway.Resource) T
	less       func(a, b T) bool
}

// Set caches one collection of the gateway for all sessions: one scan per
// cache period no matter how many sessions read it (spec D14, K18). The
// scans run detached from the requests that trigger them (single-flight).
type Set[T any] struct {
	spec        setSpec[T]
	src         Source
	ttl         time.Duration
	errTTL      time.Duration
	minForce    time.Duration
	minForceErr time.Duration
	now         func() time.Time
	logger      *slog.Logger

	mu      sync.Mutex
	good    *result[T]
	bad     *failure[T]
	cur     *run
	failing bool
}

type result[T any] struct {
	items []T
	total int
	at    time.Time
}

// failure is the latest failed scan. Its items are kept only while no
// complete set exists.
type failure[T any] struct {
	items []T
	total int
	at    time.Time
	err   error
}

// run is one scan in flight.
type run struct {
	done     chan struct{}
	loaded   atomic.Int64
	expected atomic.Int64
}

// newSet creates a Set. A nil src means no gateway is configured: every read
// then fails with ErrNotConfigured.
func newSet[T any](src Source, cfg Config, spec setSpec[T]) *Set[T] {
	s := &Set[T]{spec: spec, src: src, ttl: cfg.TTL, now: cfg.Now, logger: cfg.Logger}
	if s.ttl <= 0 {
		s.ttl = defaultTTL
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.logger == nil {
		s.logger = slog.New(slog.DiscardHandler)
	}
	s.errTTL = errTTL
	s.minForce = min(minForceAge, s.ttl)
	s.minForceErr = min(minForceErrAge, s.ttl)
	return s
}

// Snapshot returns the set, scanning the gateway first when the cached one is
// older than the TTL. With force the TTL is skipped, but not the minimum age.
// Waiting is bounded by ctx; the scan itself continues without it.
func (s *Set[T]) Snapshot(ctx context.Context, force bool) Snapshot[T] {
	s.mu.Lock()
	if s.cur == nil && !s.fresh(force) {
		s.cur = &run{done: make(chan struct{})}
		go s.scan(s.cur)
	}
	var wait <-chan struct{}
	var grace <-chan time.Time
	if s.cur != nil {
		wait = s.cur.done
		if s.good != nil {
			timer := time.NewTimer(refreshGrace)
			defer timer.Stop()
			grace = timer.C
		}
	}
	s.mu.Unlock()

	if wait != nil {
		select {
		case <-wait:
		case <-grace:
		case <-ctx.Done():
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot()
}

// fresh is called with s.mu held.
func (s *Set[T]) fresh(force bool) bool {
	now := s.now()
	switch {
	case s.bad != nil:
		age := now.Sub(s.bad.at)
		if force {
			return age < s.minForceErr
		}
		return age < s.errTTL
	case s.good != nil:
		age := now.Sub(s.good.at)
		if force {
			return age < s.minForce
		}
		return age < s.ttl
	}
	return false
}

// snapshot is called with s.mu held.
func (s *Set[T]) snapshot() Snapshot[T] {
	var snap Snapshot[T]
	if s.cur != nil {
		snap.Scanning = true
		snap.Loaded, snap.Expected = int(s.cur.loaded.Load()), int(s.cur.expected.Load())
	}
	switch {
	case s.good != nil:
		snap.Items, snap.Total, snap.Fetched, snap.Complete = s.good.items, s.good.total, s.good.at, true
		if s.bad != nil {
			snap.Err = s.bad.err
		}
	case s.bad != nil:
		snap.Items, snap.Total, snap.Fetched, snap.Err = s.bad.items, s.bad.total, s.bad.at, s.bad.err
	default:
		snap.Pending = true
	}
	return snap
}

func (s *Set[T]) scan(r *run) {
	ctx, cancel := context.WithTimeout(context.Background(), scanTimeout)
	items, total, err := s.fetch(ctx, r)
	cancel()
	sort.SliceStable(items, func(i, j int) bool { return s.spec.less(items[i], items[j]) })

	s.mu.Lock()
	now := s.now()
	if err == nil {
		s.good, s.bad = &result[T]{items: items, total: total, at: now}, nil
	} else {
		s.bad = &failure[T]{total: total, at: now, err: err}
		if s.good == nil {
			s.bad.items = items
		}
	}
	changed := (err != nil) != s.failing
	s.failing = err != nil
	s.cur = nil
	s.mu.Unlock()
	close(r.done)

	if changed && s.src != nil {
		if err != nil {
			s.logger.Warn("structure scan failed", "set", s.spec.name, "loaded", len(items), "total", total, "error", err.Error())
		} else {
			s.logger.Info("structure scan succeeded again", "set", s.spec.name, "resources", len(items))
		}
	}
}

// fetch reads all pages. Only a nil error means the set is complete; the
// items read so far come back with any error.
//
// The gateway has no snapshot or continuation token for a collection, so a
// scan can only notice the changes that leave a trace: a duplicate, a total
// that differs between pages, or a count other than the total.
func (s *Set[T]) fetch(ctx context.Context, r *run) (items []T, total int, err error) {
	if s.src == nil {
		return nil, 0, ErrNotConfigured
	}
	seen := map[string]struct{}{}
	duplicates := 0
	pages, totalChanged := 0, false
	err = s.src.EachPage(ctx, gateway.Path(s.spec.path), nil, gateway.MaxPageSize, func(col *gateway.Collection) error {
		for _, res := range col.Data {
			if _, dup := seen[res.ID]; dup {
				duplicates++
				continue
			}
			seen[res.ID] = struct{}{}
			items = append(items, s.spec.decode(res))
		}
		if pages > 0 && col.Page.Total != total {
			totalChanged = true
		}
		pages++
		total = col.Page.Total
		r.loaded.Store(int64(len(items)))
		r.expected.Store(int64(total))
		return nil
	})
	if err == nil && (duplicates > 0 || totalChanged || len(items) != total) {
		err = ErrChanged
	}
	return items, total, err
}

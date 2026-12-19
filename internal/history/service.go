// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package history

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

const (
	// pageSize is the events per request, the most the gateway allows.
	pageSize = 1000
	// MaxEvents bounds what one traversal keeps. More is not read; the
	// result then says it is incomplete instead of looking complete. At one
	// event per minute a month has 43,200 events, at one per second 2.6
	// million: those are read up to this bound and no further.
	MaxEvents = 1_000_000
	// maxTotalEvents bounds the events of all cached histories together.
	maxTotalEvents = 2 * MaxEvents

	defaultTTL = time.Minute
	// closedTTL is how long a range that ended before it was read is kept:
	// only late imports can still change it.
	closedTTL = 15 * time.Minute
	// errTTL is how long a failed traversal is remembered.
	errTTL = 10 * time.Second
	// minForceAge and minForceErrAge limit manual refreshes.
	minForceAge    = 5 * time.Second
	minForceErrAge = 2 * time.Second
	// scanTimeout bounds one traversal, which runs detached from any request,
	// once it has a slot; queueTimeout bounds the wait for the slot.
	scanTimeout  = 10 * time.Minute
	queueTimeout = 10 * time.Minute
	// refreshGrace is how long a view with an older history waits for the
	// traversal that replaces it.
	refreshGrace = time.Second
	// maxEntries bounds the histories kept in the cache.
	maxEntries = 8
	// maxScans bounds the traversals that run at a time, across all
	// sessions: each one can hold up to MaxEvents events and sends up to
	// maxPages requests. Further traversals wait for a slot.
	maxScans = 2
	// maxIDLength bounds the ID of a request.
	maxIDLength = 200
)

var (
	// ErrNotConfigured is the failure when no gateway is set up.
	ErrNotConfigured = dashboard.ErrNotConfigured
	// ErrTooMany is the failure of a traversal stopped at MaxEvents; the
	// events read are the oldest ones of the range.
	ErrTooMany = errors.New("history: more events than the viewer reads")
	// ErrChanged is the failure of a traversal whose pages do not fit
	// together (a repeated event, events out of order, or another upper
	// bound than the first page). The result is not complete.
	ErrChanged = errors.New("history: the events changed while they were read")
)

// Source is the gateway as the history needs it; *gateway.Client implements it.
type Source interface {
	GetCollection(ctx context.Context, path string, query url.Values) (*gateway.Collection, error)
}

// Config tunes the Service.
type Config struct {
	// TTL is how long a complete history is served to all sessions; one
	// minute if zero. A history that took long to read is kept longer.
	TTL time.Duration
	// Location is the time zone of the calendar days and months of the
	// ranges (TZ); UTC if nil.
	Location *time.Location
	// MaxEvents is how many events one traversal keeps; the package's
	// MaxEvents if zero or above it.
	MaxEvents int
	// Now is the clock; time.Now if nil.
	Now    func() time.Time
	Logger *slog.Logger
}

// Query is a history to read: the events of the datapoint with the public
// resource ID ID in Range, read under its current DPT.
type Query struct {
	ID    string
	DPT   string
	Range Range
}

// Snapshot is a history as the latest traversal delivered it.
type Snapshot struct {
	// Events are in ascending order of time; nil until something was read.
	Events *Series
	// Analysis counts the events and draws the chart.
	Analysis
	// Start and End are the requested range [Start, End).
	Start, End time.Time
	// AsOf is the upper bound the gateway froze for the traversal: events
	// that arrived later are not part of it. Zero if the gateway did not say.
	AsOf time.Time
	// Complete means every page was read, so an empty list really means "no
	// events". A snapshot that is not complete holds what was read until the
	// traversal failed.
	Complete bool
	// Fetched is when the traversal that produced Events finished.
	Fetched time.Time
	// Err is why the latest traversal failed. With Complete it means Events
	// are an older complete history that could not be refreshed.
	Err error
	// Scanning is true while a traversal runs; Loaded is how many events it
	// has read. Queued means it still waits for other traversals to end.
	Scanning bool
	Queued   bool
	Loaded   int
	// Pending means there is nothing to show yet: the first traversal runs.
	Pending bool
}

// Service reads the histories of datapoints and shares the result between
// all sessions: one traversal per datapoint, range and cache period, however
// many sessions look at it.
type Service struct {
	src         Source
	ttl         time.Duration
	errTTL      time.Duration
	minForce    time.Duration
	minForceErr time.Duration
	loc         *time.Location
	maxEvents   int
	// maxPages bounds a traversal that does not end. Every page that
	// promises more has at least one event (traverse), so maxEvents bounds
	// the pages; this guard only names that bound, and scanTimeout bounds
	// the time.
	maxPages int
	now      func() time.Time
	logger   *slog.Logger
	// slots holds a token for each running traversal (maxScans).
	slots chan struct{}

	mu      sync.Mutex
	entries map[string]*entry
}

// entry is the cache of one history.
type entry struct {
	good    *result
	bad     *failure
	cur     *run
	failing bool
	used    time.Time
}

// events is what the entry holds in memory, a traversal in progress
// included.
func (e *entry) events() int {
	n := 0
	if e.cur != nil {
		n += int(e.cur.loaded.Load())
	}
	if e.good != nil {
		n += e.good.events.Len()
	}
	if e.bad != nil {
		n += e.bad.events.Len()
	}
	return n
}

type result struct {
	events           *Series
	analysis         Analysis
	start, end, asOf time.Time
	at               time.Time
	// ttl is how long the result is served without a new traversal.
	ttl time.Duration
}

// failure is the latest failed traversal. Its events are kept only while no
// complete history exists.
type failure struct {
	result
	err error
}

// run is one traversal in flight.
type run struct {
	done   chan struct{}
	loaded atomic.Int64
	// started is set once the traversal has a slot (maxScans).
	started atomic.Bool
}

// New creates a Service. A nil src means no gateway is configured: every read
// then fails with ErrNotConfigured.
func New(src Source, cfg Config) *Service {
	s := &Service{src: src, ttl: cfg.TTL, loc: cfg.Location, maxEvents: cfg.MaxEvents, now: cfg.Now, logger: cfg.Logger,
		entries: map[string]*entry{}, slots: make(chan struct{}, maxScans)}
	if s.maxEvents <= 0 || s.maxEvents > MaxEvents {
		s.maxEvents = MaxEvents
	}
	s.maxPages = s.maxEvents + 1
	if s.ttl <= 0 {
		s.ttl = defaultTTL
	}
	if s.loc == nil {
		s.loc = time.UTC
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.logger == nil {
		s.logger = slog.New(slog.DiscardHandler)
	}
	s.errTTL = min(errTTL, s.ttl)
	s.minForce = min(minForceAge, s.ttl)
	s.minForceErr = min(minForceErrAge, s.ttl)
	return s
}

// Read returns the history of q. A range that moves with the time (the last
// 24 hours, 7 days, month) ends when the traversal starts, so it moves on
// with every cache period. With force the TTL is skipped, but not the minimum
// age. Waiting is bounded by ctx; the traversal itself continues without it.
func (s *Service) Read(ctx context.Context, q Query, force bool) Snapshot {
	if s.src == nil {
		return Snapshot{Err: ErrNotConfigured}
	}
	if q.ID == "" || len(q.ID) > maxIDLength || len(q.DPT) > maxIDLength {
		return Snapshot{Err: &gateway.Error{Kind: gateway.KindNotFound}}
	}
	if err := q.Range.Validate(s.loc); err != nil {
		return Snapshot{Err: err}
	}
	key := q.ID + "\x00" + q.DPT + "\x00" + q.Range.key()

	s.mu.Lock()
	e := s.entry(key)
	if e.cur == nil && !s.fresh(e, force) {
		e.cur = &run{done: make(chan struct{})}
		go s.scan(q, e, e.cur)
	}
	var wait <-chan struct{}
	var grace <-chan time.Time
	if e.cur != nil {
		wait = e.cur.done
		if e.good != nil {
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
	return s.snapshot(e)
}

// entry returns the cache entry of key, evicting the least recently used ones
// that are not being read until few enough histories with few enough events
// are kept. It is called with s.mu held.
func (s *Service) entry(key string) *entry {
	e, ok := s.entries[key]
	if !ok {
		e = &entry{}
		s.entries[key] = e
	}
	e.used = s.now()
	s.evict(e)
	return e
}

// evict drops the least recently used histories that are not being read
// until few enough with few enough events are kept; keep is never dropped.
// Reads in progress are never dropped either: they are bounded by maxScans.
// It is called with s.mu held.
func (s *Service) evict(keep *entry) {
	for len(s.entries) > maxEntries || s.total() > maxTotalEvents {
		oldest, oldestKey := time.Time{}, ""
		for k, other := range s.entries {
			if other == keep || other.cur != nil {
				continue
			}
			if oldestKey == "" || other.used.Before(oldest) {
				oldest, oldestKey = other.used, k
			}
		}
		if oldestKey == "" {
			break
		}
		delete(s.entries, oldestKey)
	}
}

// total is called with s.mu held.
func (s *Service) total() int {
	n := 0
	for _, e := range s.entries {
		n += e.events()
	}
	return n
}

// fresh is called with s.mu held.
func (s *Service) fresh(e *entry, force bool) bool {
	now := s.now()
	switch {
	case e.bad != nil:
		age := now.Sub(e.bad.at)
		if force {
			return age < s.minForceErr
		}
		return age < s.errTTL
	case e.good != nil:
		age := now.Sub(e.good.at)
		if force {
			return age < s.minForce
		}
		return age < e.good.ttl
	}
	return false
}

// snapshot is called with s.mu held.
func (s *Service) snapshot(e *entry) Snapshot {
	var snap Snapshot
	if e.cur != nil {
		snap.Scanning = true
		snap.Queued = !e.cur.started.Load()
		snap.Loaded = int(e.cur.loaded.Load())
	}
	from := func(r result) {
		snap.Events, snap.Analysis, snap.Start, snap.End, snap.AsOf, snap.Fetched = r.events, r.analysis, r.start, r.end, r.asOf, r.at
	}
	switch {
	case e.good != nil:
		from(*e.good)
		snap.Complete = true
		if e.bad != nil {
			snap.Err = e.bad.err
		}
	case e.bad != nil:
		from(e.bad.result)
		snap.Err = e.bad.err
	default:
		snap.Pending = true
	}
	return snap
}

func (s *Service) scan(q Query, e *entry, r *run) {
	// Wait for a slot; the range is resolved and the traversal's time
	// counted once the read can start.
	var asOf time.Time
	var err error
	queued := time.NewTimer(queueTimeout)
	select {
	case s.slots <- struct{}{}:
		r.started.Store(true)
	case <-queued.C:
		err = &gateway.Error{Kind: gateway.KindTimeout}
	}
	queued.Stop()
	began := s.now()
	start, end := q.Range.Resolve(began, s.loc)
	res := result{start: start, end: end, events: &Series{}}
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), scanTimeout)
		asOf, err = s.fetch(ctx, q.ID, &res, r)
		cancel()
		<-s.slots
	}
	res.asOf = asOf
	res.events.seal()
	res.analysis = Analyze(res.events, q.DPT, start, end)

	s.mu.Lock()
	res.at = s.now()
	res.ttl = s.keepFor(q.Range, end, began, res.at.Sub(began))
	if err == nil {
		e.good, e.bad = &res, nil
	} else {
		e.bad = &failure{result: res, err: err}
		if e.good != nil {
			e.bad.events, e.bad.analysis = nil, Analysis{}
		}
	}
	changed := (err != nil) != e.failing
	e.failing = err != nil
	e.cur = nil
	// The finished history now counts against the limits of the cache.
	s.evict(e)
	s.mu.Unlock()
	close(r.done)

	if changed {
		if err != nil {
			s.logger.Warn("history read failed", "datapoint", q.ID, "range", q.Range.key(), "events", res.events.Len(), "error", err.Error())
		} else {
			s.logger.Info("history read succeeded again", "datapoint", q.ID, "range", q.Range.key(), "events", res.events.Len())
		}
	}
}

// keepFor is how long a history is served from the cache. A long traversal is
// not repeated at every period, and a range that was over before it was read
// only changes with late imports.
func (s *Service) keepFor(r Range, end, began time.Time, took time.Duration) time.Duration {
	ttl := max(s.ttl, 10*took)
	if r.Preset == Custom && !end.After(began) {
		ttl = max(ttl, closedTTL)
	}
	return ttl
}

// fetch follows the cursors of all pages of [res.start, res.end). Only a nil
// error means the history is complete; the events read so far are in res with
// any error.
//
// A cursor that the gateway no longer accepts (400 after the first page)
// starts the traversal again once, with a new upper bound.
func (s *Service) fetch(ctx context.Context, id string, res *result, r *run) (asOf time.Time, err error) {
	for attempt := 0; ; attempt++ {
		var rejected bool
		asOf, rejected, err = s.traverse(ctx, id, res, r)
		if !rejected || attempt > 0 {
			return asOf, err
		}
		res.events = &Series{}
		r.loaded.Store(0)
	}
}

// traverse is one pass over the pages. rejected means a page after the first
// was refused as a bad request: the cursor no longer matches.
//
// The first request freezes the upper bound of the traversal (spec 4.2), so
// later telegrams cannot shift pages. Backdated imports and deletions can
// still change the range meanwhile; the page shows asOf, not a claim of
// completeness against those.
func (s *Service) traverse(ctx context.Context, id string, res *result, r *run) (asOf time.Time, rejected bool, err error) {
	query := url.Values{
		"start": {res.start.Format(time.RFC3339Nano)},
		"end":   {res.end.Format(time.RFC3339Nano)},
		"limit": {strconv.Itoa(pageSize)},
	}
	path := gateway.Path("datapoints", id, "history-events")
	invalid := &gateway.Error{Kind: gateway.KindInvalid}
	events := res.events

	// Events come in ascending order of time. One that goes back in time, or
	// one of the latest timestamp that is repeated, shows pages that do not
	// fit together. The IDs of earlier timestamps need not be kept: the
	// gateway's event ID encodes the timestamp and the group address (spec
	// 4.2), so a repeated ID has the same time, and an event repeated from an
	// earlier time goes back in time.
	var last time.Time
	tied := map[string]struct{}{}
	cursor := ""
	for pages := 0; ; pages++ {
		if pages >= s.maxPages {
			return asOf, false, invalid
		}
		if cursor != "" {
			query.Set("cursor", cursor)
		}
		col, err := s.src.GetCollection(ctx, path, query)
		if err != nil {
			var gwErr *gateway.Error
			return asOf, pages > 0 && errors.As(err, &gwErr) && gwErr.Status == http.StatusBadRequest, err
		}

		var meta struct {
			Query struct {
				AsOf string `json:"asOf"`
			} `json:"query"`
			Page *struct {
				NextCursor json.RawMessage `json:"nextCursor"`
			} `json:"page"`
		}
		// Without meta.page nothing says whether pages follow, so the result
		// could not be called complete.
		if err := col.DecodeMeta(&meta); err != nil || meta.Page == nil || len(meta.Page.NextCursor) == 0 {
			return asOf, false, invalid
		}
		// An asOf that does not parse cannot show that the pages share one
		// upper bound, so the answer breaks the contract.
		var got time.Time
		if meta.Query.AsOf != "" {
			parsed, perr := time.Parse(time.RFC3339Nano, meta.Query.AsOf)
			if perr != nil {
				return asOf, false, invalid
			}
			got = parsed
		}
		switch {
		case pages == 0:
			asOf = got
		case got.IsZero() != asOf.IsZero():
			// One page names the upper bound, another does not.
			return asOf, false, invalid
		case !got.Equal(asOf):
			return asOf, false, ErrChanged
		}

		for _, resource := range col.Data {
			ev, err := decodeEvent(resource)
			if err != nil {
				return asOf, false, err
			}
			switch {
			case ev.Time.Before(last):
				return asOf, false, ErrChanged
			case ev.Time.After(last):
				last = ev.Time
				clear(tied)
			}
			if _, dup := tied[ev.ID]; dup {
				return asOf, false, ErrChanged
			}
			tied[ev.ID] = struct{}{}
			if events.Len() >= s.maxEvents {
				return asOf, false, ErrTooMany
			}
			if err := events.add(ev); err != nil {
				return asOf, false, err
			}
		}
		r.loaded.Store(int64(events.Len()))

		var next *string
		if err := json.Unmarshal(meta.Page.NextCursor, &next); err != nil {
			return asOf, false, invalid
		}
		if next == nil {
			return asOf, false, nil
		}
		// A cursor that does not advance, or a page that claims more to come
		// but is empty, would loop for ever.
		if *next == "" || *next == cursor || len(col.Data) == 0 {
			return asOf, false, invalid
		}
		cursor = *next
	}
}

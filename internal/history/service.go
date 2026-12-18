// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package history

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

const (
	// Window is the range of the history view: the last 24 hours.
	Window = 24 * time.Hour

	// pageSize is the events per request, the most the gateway allows.
	pageSize = 1000
	// MaxEvents bounds what one traversal keeps. More is not read; the
	// result then says it is incomplete instead of looking complete.
	MaxEvents = 50000
	// maxPages bounds a traversal that does not end.
	maxPages = 2 * MaxEvents / pageSize

	defaultTTL = time.Minute
	// errTTL is how long a failed traversal is remembered.
	errTTL = 10 * time.Second
	// minForceAge and minForceErrAge limit manual refreshes.
	minForceAge    = 5 * time.Second
	minForceErrAge = 2 * time.Second
	// scanTimeout bounds one traversal, which runs detached from any request.
	scanTimeout = 2 * time.Minute
	// refreshGrace is how long a view with an older history waits for the
	// traversal that replaces it.
	refreshGrace = time.Second
	// maxEntries bounds the datapoints kept in the cache.
	maxEntries = 8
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
	// together (a repeated event, or another upper bound than the first
	// page). The result is not complete.
	ErrChanged = errors.New("history: the events changed while they were read")
)

// Source is the gateway as the history needs it; *gateway.Client implements it.
type Source interface {
	GetCollection(ctx context.Context, path string, query url.Values) (*gateway.Collection, error)
}

// Config tunes the Service.
type Config struct {
	// TTL is how long a complete history is served to all sessions; one
	// minute if zero.
	TTL time.Duration
	// Now is the clock; time.Now if nil.
	Now    func() time.Time
	Logger *slog.Logger
}

// Snapshot is the history of one datapoint as the latest traversal delivered it.
type Snapshot struct {
	// Events are in ascending order of time.
	Events []Event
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
	// has read.
	Scanning bool
	Loaded   int
	// Pending means there is nothing to show yet: the first traversal runs.
	Pending bool
}

// Service reads the last 24 hours of datapoints and shares the result between
// all sessions: one traversal per datapoint and cache period, however many
// sessions look at it.
type Service struct {
	src         Source
	ttl         time.Duration
	errTTL      time.Duration
	minForce    time.Duration
	minForceErr time.Duration
	now         func() time.Time
	logger      *slog.Logger

	mu      sync.Mutex
	entries map[string]*entry
}

// entry is the cache of one datapoint.
type entry struct {
	good    *result
	bad     *failure
	cur     *run
	failing bool
	used    time.Time
}

type result struct {
	events           []Event
	start, end, asOf time.Time
	at               time.Time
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
}

// New creates a Service. A nil src means no gateway is configured: every read
// then fails with ErrNotConfigured.
func New(src Source, cfg Config) *Service {
	s := &Service{src: src, ttl: cfg.TTL, now: cfg.Now, logger: cfg.Logger, entries: map[string]*entry{}}
	if s.ttl <= 0 {
		s.ttl = defaultTTL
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

// Recent returns the events of the last 24 hours of the datapoint with the
// public resource ID id. The range ends when the traversal starts, so it
// moves on with every cache period. With force the TTL is skipped, but not
// the minimum age. Waiting is bounded by ctx; the traversal itself continues
// without it.
func (s *Service) Recent(ctx context.Context, id string, force bool) Snapshot {
	if s.src == nil {
		return Snapshot{Err: ErrNotConfigured}
	}
	if id == "" || len(id) > maxIDLength {
		return Snapshot{Err: &gateway.Error{Kind: gateway.KindNotFound}}
	}

	s.mu.Lock()
	e := s.entry(id)
	if e.cur == nil && !s.fresh(e, force) {
		e.cur = &run{done: make(chan struct{})}
		go s.scan(id, e, e.cur)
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

// entry returns the cache entry of id, evicting the least recently used ones
// that are not being read. It is called with s.mu held.
func (s *Service) entry(id string) *entry {
	e, ok := s.entries[id]
	if !ok {
		e = &entry{}
		s.entries[id] = e
	}
	e.used = s.now()
	for len(s.entries) > maxEntries {
		oldest, oldestID := time.Time{}, ""
		for key, other := range s.entries {
			if other == e || other.cur != nil {
				continue
			}
			if oldestID == "" || other.used.Before(oldest) {
				oldest, oldestID = other.used, key
			}
		}
		if oldestID == "" {
			break
		}
		delete(s.entries, oldestID)
	}
	return e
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
		return age < s.ttl
	}
	return false
}

// snapshot is called with s.mu held.
func (s *Service) snapshot(e *entry) Snapshot {
	var snap Snapshot
	if e.cur != nil {
		snap.Scanning = true
		snap.Loaded = int(e.cur.loaded.Load())
	}
	from := func(r result) {
		snap.Events, snap.Start, snap.End, snap.AsOf, snap.Fetched = r.events, r.start, r.end, r.asOf, r.at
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

func (s *Service) scan(id string, e *entry, r *run) {
	ctx, cancel := context.WithTimeout(context.Background(), scanTimeout)
	end := s.now().UTC().Truncate(time.Millisecond)
	res := result{start: end.Add(-Window), end: end}
	asOf, err := s.fetch(ctx, id, &res, r)
	cancel()
	res.asOf = asOf
	sort.SliceStable(res.events, func(i, j int) bool { return res.events[i].Time.Before(res.events[j].Time) })

	s.mu.Lock()
	res.at = s.now()
	if err == nil {
		e.good, e.bad = &res, nil
	} else {
		e.bad = &failure{result: res, err: err}
		if e.good != nil {
			e.bad.events = nil
		}
	}
	changed := (err != nil) != e.failing
	e.failing = err != nil
	e.cur = nil
	s.mu.Unlock()
	close(r.done)

	if changed {
		if err != nil {
			s.logger.Warn("history read failed", "datapoint", id, "events", len(res.events), "error", err.Error())
		} else {
			s.logger.Info("history read succeeded again", "datapoint", id, "events", len(res.events))
		}
	}
}

// fetch follows the cursors of all pages of [res.start, res.end). Only a nil
// error means the history is complete; the events read so far are in res with
// any error.
//
// The first request freezes the upper bound of the traversal (spec 4.2), so
// later telegrams cannot shift pages. Backdated imports and deletions can
// still change the range meanwhile; the page shows asOf, not a claim of
// completeness against those.
func (s *Service) fetch(ctx context.Context, id string, res *result, r *run) (asOf time.Time, err error) {
	query := url.Values{
		"start": {res.start.Format(time.RFC3339Nano)},
		"end":   {res.end.Format(time.RFC3339Nano)},
		"limit": {strconv.Itoa(pageSize)},
	}
	path := gateway.Path("datapoints", id, "history-events")
	seen := map[string]struct{}{}
	cursor := ""
	for pages := 0; ; pages++ {
		if pages >= maxPages {
			return asOf, &gateway.Error{Kind: gateway.KindInvalid}
		}
		if cursor != "" {
			query.Set("cursor", cursor)
		}
		col, err := s.src.GetCollection(ctx, path, query)
		if err != nil {
			return asOf, err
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
			return asOf, &gateway.Error{Kind: gateway.KindInvalid}
		}
		// An asOf that does not parse cannot show that the pages share one
		// upper bound, so the answer breaks the contract.
		var got time.Time
		if meta.Query.AsOf != "" {
			parsed, perr := time.Parse(time.RFC3339Nano, meta.Query.AsOf)
			if perr != nil {
				return asOf, &gateway.Error{Kind: gateway.KindInvalid}
			}
			got = parsed
		}
		switch {
		case pages == 0:
			asOf = got
		case got.IsZero() != asOf.IsZero():
			// One page names the upper bound, another does not.
			return asOf, &gateway.Error{Kind: gateway.KindInvalid}
		case !got.Equal(asOf):
			return asOf, ErrChanged
		}

		for _, resource := range col.Data {
			ev, err := decodeEvent(resource)
			if err != nil {
				return asOf, err
			}
			if _, dup := seen[ev.ID]; dup {
				return asOf, ErrChanged
			}
			seen[ev.ID] = struct{}{}
			if len(res.events) >= MaxEvents {
				return asOf, ErrTooMany
			}
			res.events = append(res.events, ev)
		}
		r.loaded.Store(int64(len(res.events)))

		var next *string
		if err := json.Unmarshal(meta.Page.NextCursor, &next); err != nil {
			return asOf, &gateway.Error{Kind: gateway.KindInvalid}
		}
		if next == nil {
			return asOf, nil
		}
		// A cursor that does not advance, or a page that claims more to come
		// but is empty, would loop for ever.
		if *next == "" || *next == cursor || len(col.Data) == 0 {
			return asOf, &gateway.Error{Kind: gateway.KindInvalid}
		}
		cursor = *next
	}
}

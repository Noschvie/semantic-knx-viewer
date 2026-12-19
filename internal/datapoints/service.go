// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package datapoints

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

const (
	// PageSize is the number of datapoints per page of the list; paging
	// takes place after the search (spec 3.4).
	PageSize = 50

	defaultTTL = time.Minute
	// errTTL is how long a failed scan is remembered; without it every page
	// view would start a scan against a gateway that is down.
	errTTL = 10 * time.Second
	// minForceAge and minForceErrAge limit manual refreshes, as in dashboard.
	minForceAge    = 5 * time.Second
	minForceErrAge = 2 * time.Second
	// scanTimeout bounds one scan, which runs detached from any request.
	scanTimeout = 2 * time.Minute
	// refreshGrace is how long a view with an older list waits for the scan
	// that replaces it, before it shows the older list marked as updating.
	refreshGrace = time.Second
	// maxIDLength bounds the ID of a detail request.
	maxIDLength = 200
	// maxQueryRunes bounds a search term.
	maxQueryRunes = 100
)

var (
	// ErrNotConfigured is the failure when no gateway is set up.
	ErrNotConfigured = dashboard.ErrNotConfigured
	// ErrChanged is the failure of a scan that read all pages but found the
	// set changed meanwhile (duplicates, or another count than announced).
	// The API gives no consistent snapshot, so the result is not complete.
	ErrChanged = errors.New("datapoints: the set changed while it was read")
)

// Source is the gateway as the datapoints need it; *gateway.Client implements it.
type Source interface {
	EachPage(ctx context.Context, path string, query url.Values, pageSize int, fn func(*gateway.Collection) error) error
	GetResource(ctx context.Context, path string, query url.Values) (*gateway.Document, error)
}

// Config tunes the Service.
type Config struct {
	// TTL is how long a complete scan is served to all sessions; one minute
	// if zero.
	TTL time.Duration
	// Now is the clock; time.Now if nil.
	Now    func() time.Time
	Logger *slog.Logger
}

// Snapshot is the datapoint set as the latest scan delivered it.
type Snapshot struct {
	// Items are sorted by name.
	Items []Datapoint
	// Complete means every page was read, so counts and "no matches" are
	// reliable. A snapshot that is not complete holds what was read until the
	// scan failed.
	Complete bool
	// Total is the number of datapoints the gateway announced.
	Total int
	// Fetched is when the scan that produced Items finished.
	Fetched time.Time
	// Err is why the latest scan failed. With Complete it means Items are an
	// older complete list that could not be refreshed.
	Err error
	// Scanning is true while a scan runs; Loaded and Expected show how far
	// it is (Expected is 0 until the first page arrived).
	Scanning         bool
	Loaded, Expected int
	// Pending means there is nothing to show yet: the first scan is running.
	Pending bool
}

// Service caches the datapoint set for all sessions: one scan per cache
// period no matter how many sessions search (spec 4.4 A3, K10).
type Service struct {
	src         Source
	ttl         time.Duration
	errTTL      time.Duration
	minForce    time.Duration
	minForceErr time.Duration
	now         func() time.Time
	logger      *slog.Logger

	mu      sync.Mutex
	good    *result
	bad     *failure
	cur     *run
	failing bool
}

type result struct {
	items []Datapoint
	total int
	at    time.Time
}

// failure is the latest failed scan. Its items are kept only while no
// complete list exists.
type failure struct {
	items []Datapoint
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

// New creates a Service. A nil src means no gateway is configured: every read
// then fails with ErrNotConfigured.
func New(src Source, cfg Config) *Service {
	s := &Service{src: src, ttl: cfg.TTL, now: cfg.Now, logger: cfg.Logger}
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

// Snapshot returns the datapoint set, scanning the gateway first when the
// cached one is older than the TTL. With force the TTL is skipped, but not
// the minimum age. Waiting is bounded by ctx; the scan itself continues
// without it.
func (s *Service) Snapshot(ctx context.Context, force bool) Snapshot {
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
func (s *Service) fresh(force bool) bool {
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
func (s *Service) snapshot() Snapshot {
	var snap Snapshot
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

func (s *Service) scan(r *run) {
	ctx, cancel := context.WithTimeout(context.Background(), scanTimeout)
	items, total, err := s.fetch(ctx, r)
	cancel()
	sort.SliceStable(items, func(i, j int) bool { return less(items[i], items[j]) })

	s.mu.Lock()
	now := s.now()
	if err == nil {
		s.good, s.bad = &result{items: items, total: total, at: now}, nil
	} else {
		s.bad = &failure{total: total, at: now, err: err}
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
			s.logger.Warn("datapoint scan failed", "loaded", len(items), "total", total, "error", err.Error())
		} else {
			s.logger.Info("datapoint scan succeeded again", "datapoints", len(items))
		}
	}
}

func less(a, b Datapoint) bool {
	if a.nameLower != b.nameLower {
		return a.nameLower < b.nameLower
	}
	if a.GA != b.GA {
		return a.GA < b.GA
	}
	return a.ID < b.ID
}

// fetch reads all pages. Only a nil error means the set is complete; the
// items read so far come back with any error.
//
// The gateway has no snapshot or continuation token for the list, so a scan
// can only notice the changes that leave a trace: a duplicate, a total that
// differs between pages, or a count other than the total. A datapoint that
// is replaced by another one between two pages, with the total unchanged,
// goes unnoticed until the next scan.
func (s *Service) fetch(ctx context.Context, r *run) (items []Datapoint, total int, err error) {
	if s.src == nil {
		return nil, 0, ErrNotConfigured
	}
	seen := map[string]struct{}{}
	duplicates := 0
	pages, totalChanged := 0, false
	err = s.src.EachPage(ctx, gateway.Path("datapoints"), nil, gateway.MaxPageSize, func(col *gateway.Collection) error {
		for _, res := range col.Data {
			if _, dup := seen[res.ID]; dup {
				duplicates++
				continue
			}
			seen[res.ID] = struct{}{}
			items = append(items, decode(res))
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

// Get reads one datapoint by its public resource ID. It is not cached: the
// detail page shows the value of now, and one small request per open page
// and poll is cheap. An unknown ID is a gateway.KindNotFound error.
func (s *Service) Get(ctx context.Context, id string) (Datapoint, time.Time, error) {
	if s.src == nil {
		return Datapoint{}, time.Time{}, ErrNotConfigured
	}
	if id == "" || len(id) > maxIDLength {
		return Datapoint{}, time.Time{}, &gateway.Error{Kind: gateway.KindNotFound}
	}
	doc, err := s.src.GetResource(ctx, gateway.Path("datapoints", id), nil)
	if err != nil {
		return Datapoint{}, time.Time{}, err
	}
	return decode(doc.Data), s.now(), nil
}

// Page is one page of the search result.
type Page struct {
	Items []Datapoint
	// Number is the page shown, from 1; a request beyond the last page is
	// moved to the last one.
	Number int
	// Pages is the number of pages, at least 1.
	Pages int
	// Matches is the number of datapoints that match.
	Matches int
	// First and Last are the 1-based positions of Items among the matches;
	// both 0 without matches.
	First, Last int
}

// Search returns one page of the datapoints that contain query in their name,
// group address, DPT or resource ID, case-insensitively. An empty query
// matches all. page counts from 1.
func (s Snapshot) Search(query string, page int) Page {
	query = NormalizeQuery(query)
	matches := s.Items
	if query != "" {
		q := strings.ToLower(query)
		matches = make([]Datapoint, 0, len(s.Items)/4)
		for _, d := range s.Items {
			if strings.Contains(d.nameLower, q) || strings.Contains(d.gaLower, q) ||
				strings.Contains(d.dptLower, q) || strings.Contains(d.idLower, q) {
				matches = append(matches, d)
			}
		}
	}

	pages := max((len(matches)+PageSize-1)/PageSize, 1)
	page = min(max(page, 1), pages)
	out := Page{Number: page, Pages: pages, Matches: len(matches)}
	if len(matches) > 0 {
		from := (page - 1) * PageSize
		to := min(from+PageSize, len(matches))
		out.Items = matches[from:to]
		out.First, out.Last = from+1, to
	}
	return out
}

// NormalizeQuery trims a search term and bounds its length.
func NormalizeQuery(query string) string {
	query = strings.TrimSpace(query)
	if runes := []rune(query); len(runes) > maxQueryRunes {
		query = strings.TrimSpace(string(runes[:maxQueryRunes]))
	}
	return query
}

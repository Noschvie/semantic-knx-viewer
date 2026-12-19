// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboard

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

const (
	// TopLimit is the number of datapoints in the "most active" panel.
	TopLimit = 5
	// topHours is the period of the tile, the hourly chart and the top list.
	topHours = 24
)

// Source is the gateway as the dashboard needs it; *gateway.Client implements it.
type Source interface {
	Health(ctx context.Context) (*gateway.Health, error)
	Stats(ctx context.Context) (*gateway.Stats, error)
	EventStats(ctx context.Context, hours int) (*gateway.EventStats, error)
	TopActive(ctx context.Context, hours, limit int) ([]gateway.TopDatapoint, error)
}

// Config tunes the Service.
type Config struct {
	// TTL is the cache period of health, statistics, the 24-hour events and
	// the top list (METRICS_CACHE_TTL).
	TTL time.Duration
	// TTLDaily is the cache period of the 31-day chart (METRICS_CACHE_TTL_DAILY).
	TTLDaily time.Duration
	// GatewayTimeout is the timeout of one gateway attempt (GATEWAY_TIMEOUT);
	// the 31-day request gets at least dailyAttemptTimeout.
	GatewayTimeout time.Duration
	// LastEventWarnAfter is the age from which the last-event check warns.
	LastEventWarnAfter time.Duration
	// Location splits the days of the daily chart (TZ).
	Location *time.Location
	// Now is the clock; time.Now if nil.
	Now    func() time.Time
	Logger *slog.Logger
}

// Datapoints is the content of the "Datapoints" tile.
type Datapoints struct{ WithState, Total int }

// Database is the content of the "Database" tile.
type Database struct {
	Size string
	// FirstEvent is the oldest stored event; zero if there is none.
	FirstEvent time.Time
}

// Overview is everything the Overview page shows. A failed metric leaves the
// others intact (spec 3.7).
type Overview struct {
	Status     Status
	Events24   Metric[int]
	Datapoints Metric[Datapoints]
	Database   Metric[Database]
	Hourly     Metric[Chart]
	Daily      Metric[Chart]
	Top        Metric[[]gateway.TopDatapoint]
}

// Service caches the gateway metrics for all sessions.
type Service struct {
	cfg Config
	loc *time.Location

	health   *cell[*gateway.Health]
	stats    *cell[*gateway.Stats]
	events24 *cell[*gateway.EventStats]
	daily    *cell[*gateway.EventStats]
	top      *cell[[]gateway.TopDatapoint]
}

// New creates a Service. A nil src means no gateway is configured: every
// metric then fails with ErrNotConfigured.
func New(src Source, cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	loc := cfg.Location
	if loc == nil {
		loc = time.UTC
	}
	s := &Service{cfg: cfg, loc: loc}

	var report func(string, error)
	if src != nil && cfg.Logger != nil {
		report = func(name string, err error) {
			if err != nil {
				cfg.Logger.Warn("dashboard metric unavailable", "metric", name, "error", err.Error())
				return
			}
			cfg.Logger.Info("dashboard metric available again", "metric", name)
		}
	}

	s.health = newCellFor(s, "health", cfg.TTL, minForceAge, errorTTL, report, func(ctx context.Context) (*gateway.Health, error) {
		if src == nil {
			return nil, ErrNotConfigured
		}
		return src.Health(ctx)
	})
	s.stats = newCellFor(s, "stats", cfg.TTL, minForceAge, errorTTL, report, func(ctx context.Context) (*gateway.Stats, error) {
		if src == nil {
			return nil, ErrNotConfigured
		}
		return src.Stats(ctx)
	})
	s.events24 = newCellFor(s, "events-24h", cfg.TTL, minForceAge, errorTTL, report, func(ctx context.Context) (*gateway.EventStats, error) {
		if src == nil {
			return nil, ErrNotConfigured
		}
		return src.EventStats(ctx, topHours)
	})
	s.daily = newCellFor(s, "events-31d", cfg.TTLDaily, minForceDailyAge, errorTTLDaily, report, func(ctx context.Context) (*gateway.EventStats, error) {
		if src == nil {
			return nil, ErrNotConfigured
		}
		return src.EventStats(gateway.WithAttemptTimeout(ctx, dailyAttemptTimeout), dailyFetchHours(cfg.Now(), loc))
	})
	s.daily.deadline = dailyDeadline(cfg.GatewayTimeout)
	s.top = newCellFor(s, "top-active", cfg.TTL, minForceAge, errorTTL, report, func(ctx context.Context) ([]gateway.TopDatapoint, error) {
		if src == nil {
			return nil, ErrNotConfigured
		}
		return src.TopActive(ctx, topHours, TopLimit)
	})
	return s
}

// Warm starts the retrieval of every metric in the background and returns at
// once, so the first page view after a start does not wait for the gateway.
func (s *Service) Warm() {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // start the retrievals, wait for none
	s.Overview(ctx, false)
}

func newCellFor[T any](s *Service, name string, ttl, minForce, errTTL time.Duration, report func(string, error), fetch func(context.Context) (T, error)) *cell[T] {
	return &cell[T]{name: name, clock: s.cfg.Now, ttl: ttl, minForce: min(minForce, ttl), errTTL: min(errTTL, ttl),
		deadline: fetchTimeout, fetch: fetch, report: report}
}

// Status returns the overall status and its checks. Waiting is bounded by
// ctx; with force the caches are skipped as far as the minimum age allows.
func (s *Service) Status(ctx context.Context, force bool) Status {
	var health Metric[*gateway.Health]
	var stats Metric[*gateway.Stats]
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); health = s.health.get(ctx, "", force) }()
	go func() { defer wg.Done(); stats = s.stats.get(ctx, "", force) }()
	wg.Wait()
	return deriveStatus(health, stats, s.cfg.Now(), s.cfg.LastEventWarnAfter)
}

// Overview returns all metrics of the Overview page; the retrievals run in
// parallel.
func (s *Service) Overview(ctx context.Context, force bool) Overview {
	var (
		o      Overview
		events Metric[*gateway.EventStats]
		daily  Metric[*gateway.EventStats]
		wg     sync.WaitGroup
	)
	wg.Add(4)
	go func() { defer wg.Done(); o.Status = s.Status(ctx, force) }()
	go func() { defer wg.Done(); events = s.events24.get(ctx, "", force) }()
	go func() { defer wg.Done(); o.Top = s.top.get(ctx, "", force) }()
	go func() {
		defer wg.Done()
		daily = s.daily.get(ctx, s.cfg.Now().In(s.loc).Format(time.DateOnly), force)
	}()
	wg.Wait()

	o.Events24 = derive(events, func(es *gateway.EventStats) int { return es.TotalEvents })
	o.Hourly = derive(events, hourlyChart)
	o.Datapoints = derive(o.Status.Stats, func(st *gateway.Stats) Datapoints {
		return Datapoints{WithState: st.States, Total: st.DatapointMappings}
	})
	o.Database = derive(o.Status.Stats, func(st *gateway.Stats) Database {
		return Database{Size: st.DatabaseSize, FirstEvent: st.FirstEvent}
	})
	o.Daily = s.dailyChart(daily, o.Status.Stats)
	return o
}

// dailyChart needs the event counts and the oldest event: without either,
// the days before the first event could not be told from zeros.
func (s *Service) dailyChart(events Metric[*gateway.EventStats], stats Metric[*gateway.Stats]) Metric[Chart] {
	out := Metric[Chart]{Err: events.Err, Pending: events.Pending || stats.Pending, Fetched: events.Fetched}
	// The chart was last good when both inputs were: the older of the two.
	if !events.LastOK.IsZero() && !stats.LastOK.IsZero() {
		out.LastOK = events.LastOK
		if stats.LastOK.Before(out.LastOK) {
			out.LastOK = stats.LastOK
		}
	}
	if out.Err == nil {
		out.Err = stats.Err
	}
	if stats.Fetched.Before(out.Fetched) {
		out.Fetched = stats.Fetched
	}
	if out.Err != nil || out.Pending {
		out.Pending = out.Pending && out.Err == nil
		return out
	}
	out.Value = dailyChart(events.Value, stats.Value.FirstEvent, s.loc)
	return out
}

func derive[A, B any](m Metric[A], f func(A) B) Metric[B] {
	out := Metric[B]{Fetched: m.Fetched, Err: m.Err, LastOK: m.LastOK, Pending: m.Pending}
	if m.OK() {
		out.Value = f(m.Value)
	}
	return out
}

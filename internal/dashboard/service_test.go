// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type fakeSource struct {
	clock *clock
	// gate, if not nil, holds every call until it is closed.
	gate chan struct{}

	mu        sync.Mutex
	calls     map[string]int
	healthErr error
	statsErr  error
	eventsErr error
	topErr    error
	health    *gateway.Health
	stats     *gateway.Stats
	hourly    []gateway.HourBucket
	top       []gateway.TopDatapoint
	// The arguments of the latest calls, to check the requested periods.
	dailyHours int
	topArgs    [2]int
}

func newFakeSource(c *clock) *fakeSource {
	return &fakeSource{
		clock: c,
		calls: map[string]int{},
		health: &gateway.Health{Status: "healthy", Version: "1.2.3", Checks: []gateway.HealthCheck{
			{Name: "database", Status: "ok", Detail: "connected"},
			{Name: "knx", Status: "ok", Detail: "tunnel up"},
			{Name: "semantic", Status: "ok", Detail: "loaded"},
		}},
		stats: &gateway.Stats{
			Events: 1000, States: 9, DatapointMappings: 10, DatabaseSize: "12 MB",
			FirstEvent: c.Now().Add(-90 * 24 * time.Hour), LastEvent: c.Now().Add(-2 * time.Minute),
		},
		top: []gateway.TopDatapoint{{ID: "a", GA: "1/1/1", EventCount: 5, Name: "Hall"}},
	}
}

func (f *fakeSource) enter(ctx context.Context, name string) {
	f.mu.Lock()
	f.calls[name]++
	f.mu.Unlock()
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
		}
	}
}

func (f *fakeSource) count(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[name]
}

func (f *fakeSource) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		n += c
	}
	return n
}

func (f *fakeSource) Health(ctx context.Context) (*gateway.Health, error) {
	f.enter(ctx, "health")
	return f.health, f.healthErr
}

func (f *fakeSource) Stats(ctx context.Context) (*gateway.Stats, error) {
	f.enter(ctx, "stats")
	return f.stats, f.statsErr
}

func (f *fakeSource) EventStats(ctx context.Context, hours int) (*gateway.EventStats, error) {
	// The 24-hour figures and the 31-day chart under their own names, so a
	// daily request of the wrong length cannot pass as either.
	name := "events:24"
	if hours != topHours {
		name = "events:daily"
		f.mu.Lock()
		f.dailyHours = hours
		f.mu.Unlock()
	}
	f.enter(ctx, name)
	if f.eventsErr != nil {
		return nil, f.eventsErr
	}
	now := f.clock.Now().UTC()
	es := &gateway.EventStats{Since: now.Add(-time.Duration(hours) * time.Hour), Hours: hours, Hourly: f.hourly}
	for _, b := range f.hourly {
		es.TotalEvents += b.Count
	}
	return es, nil
}

func (f *fakeSource) TopActive(ctx context.Context, hours, limit int) ([]gateway.TopDatapoint, error) {
	f.mu.Lock()
	f.topArgs = [2]int{hours, limit}
	f.mu.Unlock()
	f.enter(ctx, "top")
	return f.top, f.topErr
}

func newService(t *testing.T, src Source, c *clock, loc *time.Location) *Service {
	t.Helper()
	return New(src, Config{
		TTL: time.Minute, TTLDaily: 15 * time.Minute, LastEventWarnAfter: time.Hour,
		Location: loc, Now: c.Now,
	})
}

func newClock(t *testing.T, value string) *clock {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return &clock{t: parsed}
}

func TestFiveSessionsShareOneRetrievalPerMetric(t *testing.T) {
	c := newClock(t, "2026-06-15T10:30:00Z")
	src := newFakeSource(c)
	src.gate = make(chan struct{})
	svc := newService(t, src, c, time.UTC)

	var wg sync.WaitGroup
	results := make([]Overview, 20)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = svc.Overview(context.Background(), false)
		}()
	}
	time.Sleep(100 * time.Millisecond)
	close(src.gate)
	wg.Wait()

	want := map[string]int{"health": 1, "stats": 1, "events:24": 1, "events:daily": 1, "top": 1}
	if want, got := dailyFetchHours(c.Now(), time.UTC), src.dailyHours; got != want {
		t.Errorf("daily chart asked for %d hours, want %d", got, want)
	}
	if src.topArgs != [2]int{topHours, TopLimit} {
		t.Errorf("top-active asked for hours and limit %v, want [%d %d]", src.topArgs, topHours, TopLimit)
	}
	for name, n := range want {
		if got := src.count(name); got != n {
			t.Errorf("%s retrieved %d times, want %d", name, got, n)
		}
	}
	if src.total() != 5 {
		t.Errorf("%d gateway requests, want 5", src.total())
	}
	for i, o := range results {
		if !o.Events24.OK() || !o.Daily.OK() || o.Status.Level != LevelHealthy {
			t.Fatalf("session %d got %+v", i, o)
		}
	}

	// Before refreshShare of the cache periods nothing is retrieved again.
	first := results[0].Events24.Fetched
	c.Advance(40 * time.Second)
	svc.Overview(context.Background(), false)
	if src.total() != 5 {
		t.Errorf("%d gateway requests before the refresh point, want 5", src.total())
	}

	// From 80 % of the 60s period on, a read gets the cached values at once
	// and refreshes everything but the daily chart in the background.
	c.Advance(10 * time.Second)
	if o := svc.Overview(context.Background(), false); !o.Events24.OK() || !o.Events24.Fetched.Equal(first) {
		t.Errorf("read at the refresh point = %+v, want the cached value at once", o.Events24)
	}
	waitForCalls(t, src, 9)
	if src.count("events:daily") != 1 {
		t.Errorf("calls = %v", src.calls)
	}

	// The daily chart (15 min) is refreshed from 12 min on.
	c.Advance(12 * time.Minute)
	svc.Overview(context.Background(), false)
	waitFor(t, "the daily chart's background refresh", func() bool { return src.count("events:daily") == 2 })
}

// waitForCalls waits until the fake gateway got n requests in total.
func waitForCalls(t *testing.T, src *fakeSource, n int) {
	t.Helper()
	waitFor(t, fmt.Sprintf("%d gateway requests", n), func() bool { return src.total() == n })
	time.Sleep(20 * time.Millisecond)
	if got := src.total(); got != n {
		t.Fatalf("%d gateway requests, want %d", got, n)
	}
}

func TestFailureIsRemembered(t *testing.T) {
	c := newClock(t, "2026-06-15T10:30:00Z")
	src := newFakeSource(c)
	src.topErr = &gateway.Error{Kind: gateway.KindServer, Status: 500, Attempts: 3}
	svc := newService(t, src, c, time.UTC)

	o := svc.Overview(context.Background(), false)
	if o.Top.OK() || o.Top.Err == nil || !o.Events24.OK() {
		t.Fatalf("a failed top list must not affect the rest: %+v", o)
	}
	if !CanRetry(o.Top.Err) || Message(o.Top.Err) != gateway.KindServer.Message() {
		t.Errorf("message = %q", Message(o.Top.Err))
	}

	svc.Overview(context.Background(), false)
	if src.count("top") != 1 {
		t.Errorf("a failing gateway was asked %d times within the error TTL", src.count("top"))
	}
	// A manual retry right after the failure is held back as well.
	svc.Overview(context.Background(), true)
	if src.count("top") != 1 {
		t.Errorf("forced retry within %s was not held back", minForceErrAge)
	}
	c.Advance(3 * time.Second)
	svc.Overview(context.Background(), true)
	if src.count("top") != 2 {
		t.Errorf("forced retry not sent: %d", src.count("top"))
	}

	// Recovery shows the value again; a later failure hides the old value.
	src.topErr = nil
	c.Advance(3 * time.Second)
	o = svc.Overview(context.Background(), true)
	if !o.Top.OK() || len(o.Top.Value) != 1 {
		t.Fatalf("top = %+v", o.Top)
	}
	src.topErr = errors.New("boom")
	c.Advance(2 * time.Minute)
	o = svc.Overview(context.Background(), false)
	if o.Top.OK() || o.Top.Value != nil || o.Top.LastOK.IsZero() || Message(o.Top.Err) == "boom" {
		t.Errorf("stale value after a failure: %+v", o.Top)
	}
}

func TestForcedRefreshRespectsMinimumAge(t *testing.T) {
	c := newClock(t, "2026-06-15T10:30:00Z")
	src := newFakeSource(c)
	svc := newService(t, src, c, time.UTC)
	svc.Overview(context.Background(), false)
	before := src.total()
	svc.Overview(context.Background(), true)
	if src.total() != before {
		t.Error("forced refresh inside the minimum age reached the gateway")
	}
	c.Advance(6 * time.Second)
	svc.Overview(context.Background(), true)
	if src.total() != before+4 {
		t.Errorf("forced refresh sent %d requests, want 4 (health, stats, 24 h events, top)", src.total()-before)
	}
}

func TestSlowGatewayYieldsPendingWhileRetrievalContinues(t *testing.T) {
	c := newClock(t, "2026-06-15T10:30:00Z")
	src := newFakeSource(c)
	src.gate = make(chan struct{})
	svc := newService(t, src, c, time.UTC)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	o := svc.Overview(ctx, false)
	if !o.Events24.Pending || o.Events24.OK() || o.Events24.Err != nil || !o.Status.Pending {
		t.Fatalf("slow retrieval = %+v", o.Events24)
	}
	if o.Status.Level != LevelUnknown {
		t.Errorf("level while pending = %s", o.Status.Level)
	}

	close(src.gate)
	deadline := time.Now().Add(2 * time.Second)
	for {
		o = svc.Overview(context.Background(), false)
		if o.Events24.OK() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("retrieval never finished: %+v", o.Events24)
		}
	}
	if src.count("events:24") != 1 {
		t.Errorf("retrieved %d times, the first one should have continued", src.count("events:24"))
	}
}

func TestDailyChartIsRetrievedAgainAfterMidnight(t *testing.T) {
	c := newClock(t, "2026-06-15T21:50:00Z") // 23:50 in Vienna
	src := newFakeSource(c)
	loc := mustLoad(t, "Europe/Vienna")
	svc := newService(t, src, c, loc)

	first := svc.Overview(context.Background(), false)
	c.Advance(15 * time.Minute) // 00:05 on the 16th, 10 minutes before the TTL ends
	second := svc.Overview(context.Background(), false)
	if src.count("events:daily") != 2 {
		t.Fatalf("daily chart read %d times, want 2 (new day)", src.count("events:daily"))
	}
	if first.Daily.Value.Bars[DailyBars-1].Start.Day() != 15 || second.Daily.Value.Bars[DailyBars-1].Start.Day() != 16 {
		t.Error("today's bar did not move to the new day")
	}
}

func TestNoGatewayConfigured(t *testing.T) {
	c := newClock(t, "2026-06-15T10:30:00Z")
	svc := newService(t, nil, c, time.UTC)
	o := svc.Overview(context.Background(), false)
	for name, err := range map[string]error{
		"events": o.Events24.Err, "datapoints": o.Datapoints.Err, "database": o.Database.Err,
		"hourly": o.Hourly.Err, "daily": o.Daily.Err, "top": o.Top.Err,
	} {
		if !errors.Is(err, ErrNotConfigured) {
			t.Errorf("%s error = %v", name, err)
		}
	}
	if o.Status.Level != LevelUnknown || CanRetry(ErrNotConfigured) {
		t.Errorf("status = %s", o.Status.Level)
	}
	if !strings.Contains(o.Status.Check("api").Detail, "GATEWAY_URL") {
		t.Errorf("api check = %+v", o.Status.Check("api"))
	}
}

func TestStatusStaysUnknownWhileTheStatisticsLoad(t *testing.T) {
	c := newClock(t, "2026-06-15T10:30:00Z")
	src := newFakeSource(c)
	svc := newService(t, src, c, time.UTC)
	svc.health.get(context.Background(), "", false) // health is in, statistics are not

	src.gate = make(chan struct{})
	defer close(src.gate)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	st := svc.Status(ctx, false)
	if !st.Pending || st.Level != LevelUnknown {
		t.Errorf("pending %v, level %s; want pending and Unknown, never Degraded", st.Pending, st.Level)
	}
	if c := st.Check("last-event"); c.State != StateUnknown || !strings.Contains(c.Detail, "Waiting") {
		t.Errorf("last-event = %+v", c)
	}
}

func TestDailyFailureIsRememberedLonger(t *testing.T) {
	c := newClock(t, "2026-06-15T10:30:00Z")
	src := newFakeSource(c)
	src.eventsErr = &gateway.Error{Kind: gateway.KindServer, Status: 500}
	svc := newService(t, src, c, time.UTC)

	svc.Overview(context.Background(), false)
	c.Advance(30 * time.Second) // one poll later: the 24-hour figures ask again
	svc.Overview(context.Background(), false)
	if got := src.count("events:24"); got != 2 {
		t.Errorf("24-hour events read %d times, want 2", got)
	}
	if got := src.count("events:daily"); got != 1 {
		t.Errorf("daily chart read %d times within its error TTL, want 1", got)
	}
	c.Advance(time.Minute)
	svc.Overview(context.Background(), false)
	if got := src.count("events:daily"); got != 2 {
		t.Errorf("daily chart read %d times after its error TTL, want 2", got)
	}
}

func TestDailyChartIsLastGoodWhenBothInputsWere(t *testing.T) {
	c := newClock(t, "2026-06-15T10:30:00Z")
	src := newFakeSource(c)
	svc := newService(t, src, c, time.UTC)
	statsOK := c.Now()
	svc.Overview(context.Background(), false)

	c.Advance(2 * time.Minute)
	src.statsErr = &gateway.Error{Kind: gateway.KindServer, Status: 500}
	src.eventsErr = &gateway.Error{Kind: gateway.KindServer, Status: 500}
	o := svc.Overview(context.Background(), true)
	if o.Daily.OK() || !o.Daily.LastOK.Equal(statsOK) {
		t.Errorf("daily = ok %v, last good %s; want failed, last good %s", o.Daily.OK(), o.Daily.LastOK, statsOK)
	}

	fresh := newService(t, src, c, time.UTC)
	src.eventsErr = nil
	if o := fresh.Overview(context.Background(), false); !o.Daily.LastOK.IsZero() {
		t.Errorf("daily last good %s without good statistics, want none", o.Daily.LastOK)
	}
}

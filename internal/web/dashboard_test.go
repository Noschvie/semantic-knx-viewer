// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

// liveHandler is the viewer in front of the fake gateway, with the real
// dashboard service and the real clock (the fake gateway dates its events
// relative to now).
func liveHandler(t *testing.T, gw *gatewaytest.Server, location *time.Location) http.Handler {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client, err := gateway.New(gateway.Config{
		BaseURL: gw.URL, ClientID: gatewaytest.ClientID, ClientSecret: gatewaytest.ClientSecret,
		Timeout: 5 * time.Second, MaxAttempts: 1, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	return NewHandler(Dependencies{
		Version:  "test",
		Location: location,
		Logger:   logger,
		Dashboard: dashboard.New(client, dashboard.Config{
			TTL: time.Minute, TTLDaily: time.Hour, Location: location, Logger: logger,
		}),
	})
}

func TestOverviewShowsGatewayData(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithDatapoints(438))
	h := liveHandler(t, gw, time.UTC)

	resp, body := get(t, h, "/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body,
		overviewMarker,
		`<h2 class="tile-label">Events · 24 h</h2>`, `stored in the last 24 hours`,
		`376 / 438`, // GA-6 has no state: 62 of 438
		`128 MB`,
		`Events per hour`, `Events per day`, `Most active datapoints`,
		`<details class="chart-table" id="hourly-table">`,
		`<details class="chart-table" id="daily-table">`,
		`<svg class="chart-svg"`,
		`data-refresh-url="/fragments/overview"`,
		`data-refresh-url="/fragments/status"`,
		`<ol class="top-list">`,
		`<a href="/datapoints/`,
	)
	if strings.Contains(body, "Not available") {
		t.Error("a healthy gateway shows a metric as not available")
	}
	if strings.Count(body, `class="top-row"`) != 5 {
		t.Errorf("top rows = %d, want 5", strings.Count(body, `class="top-row"`))
	}
}

// The tile and the status bar are the same status from the same retrieval (K13).
func TestGatewayTileAndStatusBarAgree(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithDatapoints(10))
	h := liveHandler(t, gw, time.UTC)

	_, body := get(t, h, "/")
	// The fixture gateway reports "degraded" with a failing knx check.
	assertContains(t, body,
		`<h2 class="tile-label">Gateway</h2>`,
		`<strong>Gateway</strong><span class="status-detail">Degraded</span>`,
		`<strong>Database</strong><span class="status-detail">OK</span>`,
	)
	_, service := get(t, h, "/service")
	assertContains(t, service, "Status of the gateway", `<code class="check-name">knx</code>`, `<span class="check-state">Error</span>`)
}

func TestWithoutGatewayEverythingIsNotAvailable(t *testing.T) {
	h := newTestHandler(t, "", time.UTC)

	resp, body := get(t, h, "/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body, overviewMarker, "Not available", `<strong>Gateway</strong><span class="status-detail">Unknown</span>`)
	for _, wrong := range []string{`class="top-list"`, `class="chart-svg"`, `<div class="tile-value">0</div>`} {
		if strings.Contains(body, wrong) {
			t.Errorf("an unreachable gateway shows %q", wrong)
		}
	}
	// "not configured" cannot be fixed by asking again.
	if strings.Contains(body, "data-refresh-now") {
		t.Error("retry offered for a gateway that is not configured")
	}
}

// One failing metric does not take the others down (spec 3.7).
func TestFailedMetricStandsAlone(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithDatapoints(10))
	gw.Always(topRoute, gatewaytest.Respond(http.StatusInternalServerError))
	h := liveHandler(t, gw, time.UTC)

	_, body := get(t, h, "/")
	assertContains(t, body, `stored in the last 24 hours`, `Events per hour`, "Not available", "data-refresh-now")
	if strings.Contains(body, `class="top-list"`) {
		t.Error("top list shown although its request failed")
	}
}

func TestFragmentsAreNotBeyondTheCache(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithDatapoints(10))
	h := liveHandler(t, gw, time.UTC)
	get(t, h, "/")
	before := len(gw.Requests())

	for _, path := range []string{"/fragments/overview", "/fragments/status", "/fragments/service", "/"} {
		resp, _ := get(t, h, path)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %s", path, resp.Status)
		}
	}
	if after := len(gw.Requests()); after != before {
		t.Errorf("cached views sent %d more gateway requests", after-before)
	}
}

// K15: five sessions open the overview at once; the gateway is asked once per
// figure, not once per session.
func TestManySessionsShareOneGatewayRetrieval(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithDatapoints(10))
	h := liveHandler(t, gw, time.UTC)

	done := make(chan struct{})
	for range 5 {
		go func() {
			defer func() { done <- struct{}{} }()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/fragments/overview", nil))
		}()
	}
	for range 5 {
		<-done
	}
	for _, route := range []string{"GET /api/v2/health", statsRoute, eventsRoute, topRoute} {
		// events is asked twice: 24 hours and the day chart
		limit := 1
		if route == eventsRoute {
			limit = 2
		}
		if n := gw.Count(route); n < 1 || n > limit {
			t.Errorf("%s asked %d times, want 1..%d", route, n, limit)
		}
	}
}

const (
	statsRoute  = "GET /api/v2/stats"
	eventsRoute = "GET /api/v2/stats/events"
	topRoute    = "GET /api/v2/stats/top-active"
)

type stubDashboard struct {
	overview dashboard.Overview
	status   dashboard.Status
}

func (s stubDashboard) Overview(context.Context, bool) dashboard.Overview { return s.overview }
func (s stubDashboard) Status(context.Context, bool) dashboard.Status     { return s.status }

func stubHandler(t *testing.T, basePath string, o dashboard.Overview) http.Handler {
	t.Helper()
	return NewHandler(Dependencies{
		Version:   "test",
		BasePath:  basePath,
		Location:  time.UTC,
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:       func() time.Time { return fixtureNow },
		Dashboard: stubDashboard{overview: o, status: o.Status},
	})
}

// Names come from the gateway and may contain markup; a datapoint without an
// id has no page, so it is not a link.
func TestTopListEscapesNamesAndSkipsLinksWithoutID(t *testing.T) {
	var o dashboard.Overview
	o.Top = dashboard.Metric[[]gateway.TopDatapoint]{
		Fetched: fixtureNow,
		Value: []gateway.TopDatapoint{
			{ID: "a/b c", GA: "1/1/1", EventCount: 1, Name: `<img src=x onerror=alert(1)>`, CurrentValue: "<b>1</b>"},
			{ID: "", GA: "1/1/2", EventCount: 20, Name: "Hall"},
		},
	}
	h := stubHandler(t, "/viewer", o)

	_, body := get(t, h, "/viewer/")
	if strings.Contains(body, "<img src=x") || strings.Contains(body, "<b>1</b>") {
		t.Error("gateway text is not escaped")
	}
	assertContains(t, body,
		`href="/viewer/datapoints/a%2Fb%20c"`,
		`1 event`, `20 events`, `no value`,
		`data-refresh-url="/viewer/fragments/overview"`,
	)
	if strings.Contains(body, `<a href="/viewer/datapoints/">`) || strings.Count(body, `href="/viewer/datapoints/`) != 1 {
		t.Error("a datapoint without id is linked")
	}
}

func TestChartHasTableWithSameValues(t *testing.T) {
	var o dashboard.Overview
	o.Hourly = dashboard.Metric[dashboard.Chart]{
		Fetched: fixtureNow,
		Value: dashboard.Chart{
			Max: 7, Total: 10,
			Bars: []dashboard.Bar{
				{Start: fixtureNow.Add(-2 * time.Hour), End: fixtureNow.Add(-time.Hour), Count: 7},
				{Start: fixtureNow.Add(-time.Hour), End: fixtureNow, Count: 3},
				{Start: fixtureNow, End: fixtureNow.Add(time.Hour), Count: 0, Partial: true},
			},
		},
	}
	h := stubHandler(t, "", o)

	_, body := get(t, h, "/fragments/overview")
	assertContains(t, body, `<td class="num">7</td>`, `<td class="num">3</td>`, `bar partial`, `Still running`)
	if strings.Count(body, `<rect `) != 3 {
		t.Errorf("bars = %d, want 3", strings.Count(body, `<rect `))
	}
}

// A live part that finds the session ended reloads the page it belongs to
// (HX-Refresh), not the fragment (HX-Redirect), and the sign-in then returns
// to that page.
func TestFragmentsRequireSignIn(t *testing.T) {
	srv, _ := authServer(t, "")
	client := browser(t)
	for _, path := range []string{"/fragments/overview", "/fragments/service", "/fragments/status"} {
		resp, _ := fetch(t, client, http.MethodGet, srv.URL+path, nil, map[string]string{"HX-Request": "true", "X-Viewer-Poll": "1"})
		if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("HX-Refresh") != "true" || resp.Header.Get("HX-Redirect") != "" {
			t.Errorf("%s without session: %s, HX-Refresh %q, HX-Redirect %q", path, resp.Status, resp.Header.Get("HX-Refresh"), resp.Header.Get("HX-Redirect"))
		}
	}
}

func TestChartsWithoutEventsStayReadable(t *testing.T) {
	day := func(n int) time.Time { return fixtureNow.AddDate(0, 0, n) }
	var o dashboard.Overview
	o.Daily = dashboard.Metric[dashboard.Chart]{
		Fetched: fixtureNow,
		Value: dashboard.Chart{Bars: []dashboard.Bar{
			{Start: day(-1), End: day(0), NoData: true},
			{Start: day(0), End: day(1), NoData: true, Partial: true},
		}},
	}
	o.Hourly = dashboard.Metric[dashboard.Chart]{
		Fetched: fixtureNow,
		Value:   dashboard.Chart{Bars: []dashboard.Bar{{Start: fixtureNow, End: fixtureNow.Add(time.Hour)}}},
	}
	_, body := get(t, stubHandler(t, "", o), "/fragments/overview")
	// The upper axis label reads 0, not blank, and today stays marked running.
	if strings.Contains(body, "<span></span>") {
		t.Error("an axis label is empty")
	}
	assertContains(t, body, `bar nodata partial`, `no data, partial`)
}

func TestGatewayTileNamesTheLastGoodHealthAfterAFailure(t *testing.T) {
	lastGood := fixtureNow.Add(-3 * time.Minute)
	var o dashboard.Overview
	o.Status = dashboard.Status{LastOK: lastGood}
	h := stubHandler(t, "", o)
	for _, path := range []string{"/", "/service"} {
		_, body := get(t, h, path)
		assertContains(t, body, `Last data from <time datetime="`+lastGood.Format(time.RFC3339))
	}
}

func TestRetryButtonsCanBeToldApart(t *testing.T) {
	failed := &gateway.Error{Kind: gateway.KindServer, Status: 500}
	var o dashboard.Overview
	o.Top.Err, o.Events24.Err = failed, failed
	_, body := get(t, stubHandler(t, "", o), "/fragments/overview")
	assertContains(t, body, `data-refresh-now="top"`, `data-refresh-now="events-24h"`)
}

func TestPollIntervalIsRoundedUp(t *testing.T) {
	h := NewHandler(Dependencies{
		Version: "test", Location: time.UTC, PollInterval: 2500 * time.Millisecond,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	_, body := get(t, h, "/service")
	assertContains(t, body, `data-poll="3"`)
}

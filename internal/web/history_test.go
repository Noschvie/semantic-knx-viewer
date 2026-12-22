// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
	"github.com/noschvie/semantic-knx-viewer/internal/history"
	"github.com/noschvie/semantic-knx-viewer/internal/structure"
)

const (
	lightID = "0c2f3e1a-7b64-4d0e-9a51-3f6a8c1d2b01"
	textID  = "3f5c6b4d-ae97-4031-8d84-6c9dbf405e04"
)

// ago is a time in the last 24 hours, to the millisecond like the gateway's.
func ago(d time.Duration) time.Time { return time.Now().Add(-d).UTC().Truncate(time.Millisecond) }

func kitchenEvents(n int) []gatewaytest.HistoryEvent {
	events := make([]gatewaytest.HistoryEvent, n)
	for i := range events {
		events[i] = gatewaytest.HistoryEvent{
			Time: ago(time.Duration(i+1) * time.Minute), Value: 20 + float64(i%5), DPTAtCapture: "9.001", GA: "2/0/1",
		}
	}
	return events
}

func indexOf(t *testing.T, body, want string) int {
	t.Helper()
	i := strings.Index(body, want)
	if i < 0 {
		t.Fatalf("page lacks %q", want)
	}
	return i
}

func TestHistoryShowsTheChartAndTheEventsNewestFirst(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.SetHistory(kitchenID, []gatewaytest.HistoryEvent{
		{Time: ago(3 * time.Hour), Value: 19.0, DPTAtCapture: "9.001", GA: "2/0/1"},
		{Time: ago(2 * time.Hour), Value: 21.4, DPTAtCapture: "9.001", GA: "2/0/1"},
		{Time: ago(time.Hour), Value: 20.5, DPTAtCapture: "9.001", GA: "2/0/1"},
	})
	h := dpHandler(t, gw, "/viewer")

	resp, body := get(t, h, "/viewer/datapoints/"+kitchenID)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body,
		`id="history"`, `Showing 1–3 of 3 events, newest first`, `Events as of`,
		`<svg class="chart-svg" viewBox="0 0 1000 100"`, `class="hist-line"`, `class="hist-dots"`,
		`<span>21.4 °C</span>`, `<span>19 °C</span>`,
		`Each dot is an event.`, `data-refresh-now="history"`,
		`<th scope="col">DPT at capture</th>`, `2/0/1`,
	)
	if strings.Contains(body, "possibly incomplete") || strings.Contains(body, "DPT changed") {
		t.Error("an ordinary history carries a warning")
	}
	newest, oldest := indexOf(t, body, "20.5\u00a0°C"), indexOf(t, body, "19\u00a0°C</span>")
	if newest > oldest {
		t.Error("the table is not newest first")
	}
	if n := gw.Count("GET /api/v2/datapoints/" + kitchenID + "/history-events"); n != 1 {
		t.Errorf("history reads = %d, want 1", n)
	}
}

func TestHistoryChartForASwitch(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.SetHistory(lightID, []gatewaytest.HistoryEvent{
		{Time: ago(3 * time.Hour), Value: true, DPTAtCapture: "1.001", GA: "1/1/1"},
		{Time: ago(2 * time.Hour), Value: false, DPTAtCapture: "1.001", GA: "1/1/1"},
	})
	_, body := get(t, dpHandler(t, gw, ""), "/datapoints/"+lightID)
	assertContains(t, body, `class="hist-line"`, `<span>On</span>`, `<span>Off</span>`, `>On<`, `>Off<`, `switching between Off and On`)
}

func TestHistoryOfATextDatapointHasATableOnly(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.SetHistory(textID, []gatewaytest.HistoryEvent{{Time: ago(time.Hour), Value: "Hello", DPTAtCapture: "16.000", GA: "3/0/1"}})
	_, body := get(t, dpHandler(t, gw, ""), "/datapoints/"+textID)
	assertContains(t, body, `No chart: This type of value has no chart.`, `Hello`, `Showing 1–1 of 1 event`)
	if strings.Contains(body, "hist-line") {
		t.Error("a text datapoint has a chart")
	}
}

func TestHistoryWithoutEventsIsEmptyOnlyAfterACompleteRead(t *testing.T) {
	gw := gatewaytest.New(t)
	h := dpHandler(t, gw, "")
	_, body := get(t, h, "/datapoints/"+kitchenID)
	assertContains(t, body, `No events in this time range.`, `Events as of`)
	if strings.Contains(body, "hist-line") || strings.Contains(body, "<table class=\"dp-table hist-table\"") {
		t.Error("an empty history shows a chart or a table")
	}

	gw.Always("GET /api/v2/datapoints/"+kitchenID+"/history-events", gatewaytest.Respond(503))
	_, body = get(t, dpHandler(t, gw, ""), "/datapoints/"+kitchenID)
	assertContains(t, body, `tile-word">Not available`, `data-refresh-now="history"`, `<p class="dp-big">21.4`)
	if strings.Contains(body, "No events") {
		t.Error("a failed read says there are no events")
	}
	if strings.Contains(body, "SQLITE") {
		t.Error("gateway details leak")
	}
}

func TestHistoryPagesTheTable(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.SetHistory(kitchenID, kitchenEvents(250))
	h := dpHandler(t, gw, "/viewer")

	_, body := get(t, h, "/viewer/datapoints/"+kitchenID+"?q=kitchen")
	assertContains(t, body,
		`Showing 1–100 of 250 events, newest first`, `Page 1 of 3`,
		`href="/viewer/datapoints/`+kitchenID+`?hp=2&amp;q=kitchen#history"`,
		// The breadcrumb restores the list, not the page of the events.
		`<a href="/viewer/datapoints?q=kitchen">Datapoints</a>`,
	)
	if strings.Count(body, `scope="row"`) != 100 {
		t.Errorf("rows = %d, want 100", strings.Count(body, `scope="row"`))
	}

	_, body = get(t, h, "/viewer/datapoints/"+kitchenID+"?hp=99")
	assertContains(t, body, `Showing 201–250 of 250 events`, `Page 3 of 3`,
		`data-refresh-url="/viewer/fragments/datapoints/`+kitchenID+`/history?hp=3"`)
	if strings.Count(body, `scope="row"`) != 50 {
		t.Errorf("rows on the last page = %d, want 50", strings.Count(body, `scope="row"`))
	}
	if n := gw.Count("GET /api/v2/datapoints/" + kitchenID + "/history-events"); n != 1 {
		t.Errorf("history requests = %d, want 1 for 250 events and two page views", n)
	}
}

func TestHistoryTellsWhatItDoesNotKnowAboutTheDPT(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.SetHistory(motionID, []gatewaytest.HistoryEvent{
		{Time: ago(4 * time.Hour), Value: "1", DPTAtCapture: "1.018", GA: "6/0/1"},
		{Time: ago(3 * time.Hour), Value: "1", GA: "6/0/1", Imported: true},
		{Time: ago(2 * time.Hour), Value: "0", GA: "6/0/1"},
		{Time: ago(time.Hour), Value: nil, DPTAtCapture: "1.001", GA: "6/0/1"},
	})
	_, body := get(t, dpHandler(t, gw, ""), "/datapoints/"+motionID)
	assertContains(t, body,
		`1 event was imported from knx-lens.`, `1 event has no DPT at capture.`,
		`1 event was captured under another DPT than the current one (1.001).`, `1 event has no value.`,
		`>Imported<`, `>DPT changed<`, `>DPT unknown<`, `No value`, `No chart:`,
	)
	// Neither the changed nor the imported event is read as On under DPT 1.001.
	for _, row := range strings.Split(body, "<tr>")[1:] {
		if strings.Contains(row, ">Imported<") || strings.Contains(row, ">DPT changed<") {
			if strings.Contains(row, `>On<`) || strings.Contains(row, `>Off<`) {
				t.Errorf("an event of another or unknown DPT is interpreted: %s", row)
			}
		}
	}
}

func TestHistoryEscapesGatewayText(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.SetHistory(textID, []gatewaytest.HistoryEvent{{
		Time: ago(time.Hour), Value: `<img src=x onerror=alert(1)>`, DPTAtCapture: `<script>alert(1)</script>`, GA: "<b>x</b>",
	}})
	_, body := get(t, dpHandler(t, gw, ""), "/datapoints/"+textID)
	for _, bad := range []string{"<img src=x", "<script>alert", "<b>x</b>"} {
		if strings.Contains(body, bad) {
			t.Errorf("unescaped %q", bad)
		}
	}
}

// stubHistory serves a fixed snapshot.
type stubHistory struct{ snap history.Snapshot }

func (s stubHistory) Read(context.Context, history.Query, bool) history.Snapshot { return s.snap }

const day = 24 * time.Hour

func stubbedHistory(t *testing.T, snap history.Snapshot) string {
	t.Helper()
	if snap.Events != nil {
		snap.Analysis = history.Analyze(snap.Events, "9.001", snap.Start, snap.End)
	}
	dp := datapoints.Datapoint{ID: "x", Title: "Kitchen temperature", GA: "2/0/1", DPT: "9.001", HasState: true, Value: json.RawMessage(`21.4`)}
	// a structure that answers, so that the relations of the datapoint do not
	// show a problem next to the history's
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	gw := gatewaytest.New(t)
	client, err := gateway.New(gateway.Config{
		BaseURL: gw.URL, ClientID: gatewaytest.ClientID, ClientSecret: gatewaytest.ClientSecret,
		Timeout: 5 * time.Second, MaxAttempts: 1, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(Dependencies{
		Version: "test", Location: time.UTC, Logger: logger,
		Now: func() time.Time { return fixtureNow }, Datapoints: stubCatalog{dp: dp}, History: stubHistory{snap},
		Structure: structure.New(client, structure.Config{TTL: time.Minute, Logger: logger}),
	})
	resp, body := get(t, h, "/datapoints/x")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	return body
}

func event(at time.Time, value string) history.Event {
	return history.Event{ID: at.String(), Time: at, Value: json.RawMessage(value), ValueType: "number", DPTAtCapture: "9.001", GA: "2/0/1"}
}

func TestHistoryStates(t *testing.T) {
	start := fixtureNow.Add(-day)
	two := history.NewSeries([]history.Event{event(start.Add(time.Hour), `20`), event(start.Add(2*time.Hour), `21`)})
	base := history.Snapshot{Events: two, Start: start, End: fixtureNow, Fetched: fixtureNow}
	broken := &gateway.Error{Kind: gateway.KindServer}

	tests := []struct {
		name    string
		snap    history.Snapshot
		want    []string
		notWant []string
	}{
		{"loading", history.Snapshot{Pending: true, Scanning: true, Loaded: 3000},
			[]string{`Loaded 3,000 events so far.`, `data-pending`}, []string{`No events`, `tile-word">Not available`}},
		{"loading without progress", history.Snapshot{Pending: true, Scanning: true},
			[]string{`Waiting for the gateway.`, `data-pending`}, nil},
		{"refreshing", func() history.Snapshot { s := base; s.Complete, s.Scanning, s.Loaded = true, true, 500; return s }(),
			[]string{`Loaded 500 events so far.`, `Showing 1–2 of 2 events`, `data-pending`}, []string{`possibly incomplete`}},
		{"partial", func() history.Snapshot { s := base; s.Err = broken; return s }(),
			[]string{`The history is possibly incomplete`, `Only 2 events could be read.`, `Showing 1–2 of 2 events, newest first read so far`, `data-refresh-now="history">Retry`},
			[]string{`No events`}},
		{"too many", func() history.Snapshot { s := base; s.Err = history.ErrTooMany; return s }(),
			[]string{`The history is possibly incomplete`, `more events in this range than the viewer reads (1,000,000)`, `Choose a shorter range.`, `These are the oldest 2 events of the range.`},
			[]string{`>Retry<`}},
		{"changed while read", func() history.Snapshot { s := base; s.Err = history.ErrChanged; return s }(),
			[]string{`The events changed while they were read.`, `>Retry<`}, nil},
		{"outdated", func() history.Snapshot { s := base; s.Complete, s.Err = true, broken; return s }(),
			[]string{`The history could not be refreshed`, `Showing the history from`, `Showing 1–2 of 2 events, newest first<`}, []string{`possibly incomplete`}},
		{"failed", history.Snapshot{Err: broken, Start: start, End: fixtureNow},
			[]string{`tile-word">Not available`, `data-refresh-now="history">Retry`}, []string{`No events`, `hist-line`}},
		{"not configured", history.Snapshot{Err: history.ErrNotConfigured},
			[]string{`tile-word">Not available`}, []string{`No events`}},
		{"empty", history.Snapshot{Complete: true, Start: start, End: fixtureNow, Fetched: fixtureNow},
			[]string{`No events in this time range.`}, []string{`hist-line`, `tile-word">Not available`}},
		{"empty but outdated", history.Snapshot{Complete: true, Err: broken, Start: start, End: fixtureNow, Fetched: fixtureNow},
			[]string{`The history could not be refreshed`, `No events in this time range.`}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := stubbedHistory(t, tt.snap)
			assertContains(t, body, tt.want...)
			for _, bad := range tt.notWant {
				if strings.Contains(body, bad) {
					t.Errorf("page contains %q", bad)
				}
			}
			if strings.Contains(body, "KindServer") {
				t.Error("an internal error text leaks")
			}
		})
	}
}

func TestHistoryChartGeometry(t *testing.T) {
	start := fixtureNow.Add(-day)
	snap := history.Snapshot{Start: start, End: fixtureNow}
	point := func(d time.Duration, v float64) history.Point { return history.Point{Time: start.Add(d), Value: v} }
	times := func(t [4]Tick) [4]string { return [4]string{t[0].Time, t[1].Time, t[2].Time, t[3].Time} }

	c := newHistoryChart(history.Plot{
		Kind: datapoints.KindNumeric, Min: 10, Max: 20, Unit: "°C", Count: 3,
		Points: []history.Point{point(0, 10), point(12*time.Hour, 20), point(day, 15)},
	}, "9.001", "the last 24 hours", snap, time.UTC)
	if c.Line != "M0.0 94.0H500.0V6.0H1000.0V50.0" {
		t.Errorf("line = %q", c.Line)
	}
	if c.Dots != "M0.0 94.0h.1M500.0 6.0h.1M1000.0 50.0h.1" || c.Bars != "" || c.Reduced != "" {
		t.Errorf("dots = %q, bars = %q, reduced = %q", c.Dots, c.Bars, c.Reduced)
	}
	if c.Top != "20 °C" || c.Bottom != "10 °C" || c.Flat {
		t.Errorf("labels = %q, %q, flat %v", c.Top, c.Bottom, c.Flat)
	}
	if want := [4]string{"12:00", "20:00", "04:00", "12:00"}; times(c.Ticks) != want || c.Tall {
		t.Errorf("ticks = %v, want %v", c.Ticks, want)
	}
	if want := "Chart of 3 events over the last 24 hours, values from 10 °C to 20 °C."; c.Summary != want {
		t.Errorf("summary = %q", c.Summary)
	}
	vienna, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	local := newHistoryChart(history.Plot{Kind: datapoints.KindNumeric, Min: 1, Max: 2, Count: 1, Points: []history.Point{point(0, 1)}}, "9.001", "the last 24 hours", snap, vienna)
	if want := [4]string{"13:00", "21:00", "05:00", "13:00"}; times(local.Ticks) != want {
		t.Errorf("ticks in Vienna = %v, want %v", local.Ticks, want)
	}
	if c.Uncertain != "" {
		t.Errorf("a chart of certain points is marked uncertain: %q", c.Uncertain)
	}

	flat := newHistoryChart(history.Plot{Kind: datapoints.KindNumeric, Min: 7, Max: 7, Count: 1, Points: []history.Point{point(time.Hour, 7)}}, "9.001", "the last 24 hours", snap, time.UTC)
	if !flat.Flat || !strings.HasPrefix(flat.Line, "M41.7 50.0") {
		t.Errorf("flat = %+v", flat)
	}

	sw := newHistoryChart(history.Plot{
		Kind: datapoints.KindBinary, Off: "Off", On: "On", Count: 2, Points: []history.Point{point(time.Hour, 1), point(2*time.Hour, 0)},
	}, "1.001", "the last 24 hours", snap, time.UTC)
	if sw.Top != "On" || sw.Bottom != "Off" || !strings.Contains(sw.Line, "V94.0") || !strings.HasPrefix(sw.Line, "M41.7 6.0") {
		t.Errorf("switch = %+v", sw)
	}
}

func TestHistoryChartTicksFollowTheRange(t *testing.T) {
	vienna, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 1, 7, 0, 0, 0, time.UTC)

	week, tall := ticks(start, start.Add(7*day), vienna)
	if !tall || week[0] != (Tick{"1 Dec", "08:00"}) || week[1] != (Tick{"3 Dec", "16:00"}) || week[3] != (Tick{"8 Dec", "08:00"}) {
		t.Errorf("7 days: %+v, tall %v", week, tall)
	}
	hours, tall := ticks(start, start.Add(36*time.Hour), vienna)
	if tall || hours[0] != (Tick{"", "08:00"}) {
		t.Errorf("36 hours: %+v, tall %v", hours, tall)
	}
	minutes, tall := ticks(start, start.Add(5*time.Minute), vienna)
	if tall || minutes[0] != (Tick{"", "08:00:00"}) || minutes[3] != (Tick{"", "08:05:00"}) {
		t.Errorf("5 minutes: %+v, tall %v", minutes, tall)
	}
}

func TestHistoryReducedChartDrawsSlicesAndSaysSo(t *testing.T) {
	start := fixtureNow.Add(-30 * day)
	snap := history.Snapshot{Start: start, End: fixtureNow}
	c := newHistoryChart(history.Plot{
		Kind: datapoints.KindNumeric, Min: 10, Max: 20, Count: 3000, Reduced: true,
		Slices: []history.Slice{
			{Index: 0, Min: 10, Max: 10, Last: 10, Count: 5},
			{Index: 250, Min: 10, Max: 20, Last: 15, Count: 9},
		},
	}, "9.001", "the last month", snap, time.UTC)
	if c.Line != "M1.0 94.0H501.0V50.0" || c.Dots != "M1.0 94.0h.1M501.0 50.0h.1" || c.Bars != "M501.0 6.0V94.0" {
		t.Errorf("line %q, dots %q, bars %q", c.Line, c.Dots, c.Bars)
	}
	if !strings.HasPrefix(c.Reduced, "Reduced: the 3,000 events are drawn as up to 500 time slices.") || !strings.Contains(c.Reduced, "The table lists every event.") {
		t.Errorf("reduced = %q", c.Reduced)
	}
	if !c.Tall || !strings.Contains(c.Summary, "over the last month") || !strings.Contains(c.Summary, "Reduced to time slices.") {
		t.Errorf("tall %v, summary %q", c.Tall, c.Summary)
	}
}

func TestHistoryFragmentKeepsThePageAndRequiresNoGatewayDetail(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.SetHistory(kitchenID, kitchenEvents(150))
	h := dpHandler(t, gw, "")
	resp, body := get(t, h, "/fragments/datapoints/"+kitchenID+"/history?hp=2")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body, `Showing 101–150 of 150 events`, `Page 2 of 2`)
	if strings.Contains(body, `id="history"`) || strings.Contains(body, "hist-custom") || strings.Contains(body, "<title>") {
		t.Error("the history fragment carries the controls of the page")
	}

	// The part of the detail page that shows the value no longer holds the history.
	_, live := get(t, h, "/fragments/datapoints/"+kitchenID)
	if strings.Contains(live, "hist-table") || gw.Count("GET /api/v2/datapoints/"+kitchenID+"/history-events") != 1 {
		t.Error("the datapoint fragment reads or shows the history")
	}
	assertContains(t, live, `<title>Kitchen temperature`)
}

func TestHistoryChartMarksAReadingWithoutCaptureDPTAsUncertain(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.SetHistory(motionID, []gatewaytest.HistoryEvent{
		{Time: ago(3 * time.Hour), Value: "1", GA: "6/0/1", Imported: true, DPTAtCapture: "1.001"},
		{Time: ago(2 * time.Hour), Value: "0", DPTAtCapture: "1.001", GA: "6/0/1"},
	})
	_, body := get(t, dpHandler(t, gw, ""), "/datapoints/"+motionID)
	assertContains(t, body,
		`class="chart-svg"`,
		`The chart reads 1 event with the current DPT 1.001 although their DPT at capture is not known, so this reading is uncertain.</p>`,
		// The note on imported events says how the table shows them.
		`1 event was imported from knx-lens. Their DPT at capture is not known, so the table shows their values as sent.`,
	)
}

func TestHistoryPageSurvivesARedirectAndALoadingRead(t *testing.T) {
	// Opened by its datapointId: the page of the event table goes along.
	cat := stubCatalog{dp: datapoints.Datapoint{ID: kitchenID, Title: "Kitchen temperature", HasState: true}}
	resp, _ := get(t, catalogHandler(t, "", cat), "/datapoints/GA-3?q=kitchen&hp=2")
	if loc := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || loc != "/datapoints/"+kitchenID+"?hp=2&q=kitchen" {
		t.Errorf("redirect = %s %q", resp.Status, loc)
	}

	// While the first read still runs, the reload keeps asking for page 2.
	slow := gatewaytest.New(t)
	slow.SetHistory(kitchenID, kitchenEvents(150))
	slow.Script("GET /api/v2/datapoints/"+kitchenID+"/history-events", gatewaytest.Slow(3*time.Second))
	_, body := get(t, dpHandler(t, slow, ""), "/datapoints/"+kitchenID+"?hp=2")
	assertContains(t, body, `data-refresh-url="/fragments/datapoints/`+kitchenID+`/history?hp=2"`)
}

func TestStatusBarDoesNotWaitForTheHistory(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.SetHistory(kitchenID, kitchenEvents(10))
	gw.Script("GET /api/v2/datapoints/"+kitchenID+"/history-events", gatewaytest.Slow(3*time.Second))
	_, body := get(t, dpHandler(t, gw, ""), "/datapoints/"+kitchenID)
	// The fake gateway reports a broken KNX tunnel: the status is known.
	status := body[strings.Index(body, `class="status-bar"`):]
	if !strings.Contains(status, "Degraded") {
		t.Errorf("status bar while the history loads:\n%s", status)
	}
}

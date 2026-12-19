// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
	"github.com/noschvie/semantic-knx-viewer/internal/history"
)

const historyRoute = "GET /api/v2/datapoints/" + kitchenID + "/history-events"

func rangedGateway(t *testing.T) *gatewaytest.Server {
	t.Helper()
	gw := gatewaytest.New(t)
	gw.SetHistory(kitchenID, []gatewaytest.HistoryEvent{
		{Time: ago(10 * time.Minute), Value: 21, DPTAtCapture: "9.001", GA: "2/0/1"},
		{Time: ago(3 * day), Value: 18, DPTAtCapture: "9.001", GA: "2/0/1"},
		{Time: ago(20 * day), Value: 16, DPTAtCapture: "9.001", GA: "2/0/1"},
	})
	return gw
}

func TestHistoryPresetsReadTheirOwnRange(t *testing.T) {
	gw := rangedGateway(t)
	h := dpHandler(t, gw, "/viewer")

	_, day1 := get(t, h, "/viewer/datapoints/"+kitchenID+"?q=kitchen")
	assertContains(t, day1, `Last 24 hours`, `of 1 event`, `aria-current="true"`,
		`href="/viewer/datapoints/`+kitchenID+`?q=kitchen&amp;range=7d#history"`,
		`href="/viewer/datapoints/`+kitchenID+`?q=kitchen&amp;range=1m#history"`,
		`Times are in UTC (UTC+00:00). A range may be one calendar month at most.`)

	_, week := get(t, h, "/viewer/datapoints/"+kitchenID+"?range=7d")
	assertContains(t, week, `Last 7 days`, `of 2 events`, `Events of the last 7 days, newest first`)

	_, month := get(t, h, "/viewer/datapoints/"+kitchenID+"?range=1m")
	assertContains(t, month, `Last month`, `of 3 events`)
	if strings.Count(month, `aria-current="true"`) != 1 {
		t.Error("exactly one range is marked as current")
	}

	if n := gw.Count(historyRoute); n != 3 {
		t.Errorf("history reads = %d, want one per range", n)
	}
}

func TestHistoryCustomRange(t *testing.T) {
	gw := rangedGateway(t)
	h := dpHandler(t, gw, "")
	const layout = "2006-01-02T15:04"
	from, to := ago(5*day).Format(layout), ago(day).Format(layout)

	q := url.Values{"range": {"custom"}, "from": {from}, "to": {to}, "q": {"kitchen"}}
	resp, body := get(t, h, "/datapoints/"+kitchenID+"?"+q.Encode())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body, `Custom range`, `of 1 event`, `Events of the chosen range, newest first`,
		`name="from" value="`+from+`"`, `name="to" value="`+to+`"`,
		`href="/datapoints?q=kitchen">Datapoints</a>`)
	if strings.Contains(body, `aria-current="true"`) {
		t.Error("a preset is marked while a custom range is shown")
	}
	// The preset links leave the typed times behind; the page links keep the range.
	if strings.Contains(body, `range=7d&amp;from=`) {
		t.Error("a preset link carries the custom times")
	}
}

func TestHistoryRejectedRangesAreNotAskedOfTheGateway(t *testing.T) {
	vienna, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, query string
		want        []string
	}{
		{"before start", "range=custom&from=2026-06-02T10:00&to=2026-06-01T10:00", []string{`The start must be before the end.`}},
		{"too long", "range=custom&from=2026-01-01T00:00&to=2026-03-01T00:00", []string{`longer than one calendar month`}},
		{"gap", "range=custom&from=2026-03-29T02:30&to=2026-03-30T10:00", []string{`Start: 29 Mar 2026, 02:30 does not exist in Europe/Vienna`}},
		{"ambiguous", "range=custom&from=2026-10-24T10:00&to=2026-10-25T02:30", []string{`End: 25 Oct 2026, 02:30 happens twice in Europe/Vienna`}},
		{"junk", "range=custom&from=yesterday&to=now", []string{`Start: Enter a date and time like 2026-12-01T08:00.`}},
		{"missing", "range=custom", []string{`Start: Enter a date and time.`}},
		{"unknown", "range=1y", []string{`This range is not known.`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gw := rangedGateway(t)
			h := dpHandlerIn(t, gw, "", vienna)
			resp, body := get(t, h, "/datapoints/"+kitchenID+"?"+tc.query)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %s", resp.Status)
			}
			assertContains(t, body, append(tc.want, `role="alert"`, `This range cannot be shown`, `hist-custom`)...)
			if strings.Contains(body, `id="history-live"`) || strings.Contains(body, "hist-table") {
				t.Error("an invalid range shows or reloads a history")
			}
			if n := gw.Count(historyRoute); n != 0 {
				t.Errorf("history reads = %d, want none", n)
			}
		})
	}
}

func TestHistoryCustomRangeKeepsTypedTimesWhenRejected(t *testing.T) {
	h := dpHandler(t, rangedGateway(t), "")
	_, body := get(t, h, "/datapoints/"+kitchenID+"?range=custom&from=2026-01-01T00:00&to=2026-03-01T00:00")
	assertContains(t, body, `name="from" value="2026-01-01T00:00"`, `name="to" value="2026-03-01T00:00"`)
}

func TestHistoryFragmentCarriesTheRange(t *testing.T) {
	gw := rangedGateway(t)
	h := dpHandler(t, gw, "")

	_, page := get(t, h, "/datapoints/"+kitchenID+"?range=7d&hp=1")
	assertContains(t, page, `data-refresh-url="/fragments/datapoints/`+kitchenID+`/history?range=7d"`)

	resp, frag := get(t, h, "/fragments/datapoints/"+kitchenID+"/history?range=7d")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, frag, `of 2 events`)

	resp, bad := get(t, h, "/fragments/datapoints/"+kitchenID+"/history?range=1y")
	if resp.StatusCode != http.StatusOK || strings.Contains(bad, "hist-table") {
		t.Errorf("invalid range in the fragment: %s", resp.Status)
	}
}

func TestHistoryOfAnUnreadableDatapointAsksNothing(t *testing.T) {
	gw := rangedGateway(t)
	gw.Always("GET /api/v2/datapoints/"+kitchenID, gatewaytest.Respond(503))
	_, body := get(t, dpHandler(t, gw, ""), "/datapoints/"+kitchenID+"?range=7d")
	assertContains(t, body, `The history is shown as soon as the datapoint can be read.`,
		// The history still names the datapoint, so it can recover on its own.
		`data-refresh-url="/fragments/datapoints/`+kitchenID+`/history?range=7d"`)
	if strings.Contains(body, "/fragments/datapoints//history") {
		t.Error("the history reload has no datapoint")
	}
	if n := gw.Count(historyRoute); n != 0 {
		t.Errorf("history reads = %d, want none", n)
	}
}

func TestHistoryReducesAChartOfManyEventsButKeepsTheTable(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.SetHistory(kitchenID, kitchenEvents(2500))
	_, body := get(t, dpHandler(t, gw, ""), "/datapoints/"+kitchenID+"?range=7d")
	assertContains(t, body, `data-chart-reduced`, `Reduced: the 2,500 events are drawn as up to 500 time slices.`,
		`Showing 1–100 of 2,500 events`, `Page 1 of 25`)
	if strings.Count(body, `scope="row"`) != 100 {
		t.Errorf("rows = %d, want a full page", strings.Count(body, `scope="row"`))
	}

	_, small := get(t, dpHandler(t, rangedGateway(t), ""), "/datapoints/"+kitchenID+"?range=7d")
	if strings.Contains(small, `data-chart-reduced`) {
		t.Error("a small history is marked as reduced")
	}
}

func TestTypedInputIsCutByCharacters(t *testing.T) {
	long := strings.Repeat("ä", inputLimit+5)
	got := boundedInput(long)
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) != inputLimit {
		t.Errorf("boundedInput = %q (%d characters, valid %v)", got, utf8.RuneCountInString(got), utf8.ValidString(got))
	}
}

func TestAQueuedHistoryReadSaysWhatItWaitsFor(t *testing.T) {
	v := HistoryView{Snap: history.Snapshot{Scanning: true, Queued: true}}
	if got := v.Progress(); got != "Waiting for other history reads to finish." {
		t.Errorf("progress = %q", got)
	}
}

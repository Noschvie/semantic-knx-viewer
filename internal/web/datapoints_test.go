// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
	"github.com/noschvie/semantic-knx-viewer/internal/history"
	"github.com/noschvie/semantic-knx-viewer/internal/structure"
)

const (
	kitchenID = "2e4b5a3c-9d86-4f20-9c73-5b8cae3f4d03"
	garageID  = "5b7e8d6f-c0b9-4253-8fa6-8ebfd0627a06"
	motionID  = "6c8f9e70-d1ca-4364-90b7-9fc0e1738b07"
)

// dpHandler is the viewer in front of the fake gateway with the real
// datapoint service.
func dpHandler(t *testing.T, gw *gatewaytest.Server, basePath string) http.Handler {
	t.Helper()
	return dpHandlerIn(t, gw, basePath, time.UTC)
}

// dpHandlerIn is dpHandler with the viewer in another time zone.
func dpHandlerIn(t *testing.T, gw *gatewaytest.Server, basePath string, loc *time.Location) http.Handler {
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
		Version:    "test",
		BasePath:   basePath,
		Location:   loc,
		Logger:     logger,
		Dashboard:  dashboard.New(client, dashboard.Config{TTL: time.Minute, TTLDaily: time.Hour, Location: loc, Logger: logger}),
		Datapoints: datapoints.New(client, datapoints.Config{TTL: time.Minute, Logger: logger}),
		History:    history.New(client, history.Config{TTL: time.Minute, Location: loc, Logger: logger}),
		Structure:  structure.New(client, structure.Config{TTL: time.Minute, Logger: logger}),
	})
}

func TestDatapointListPagesAndSearch(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithDatapoints(101))
	h := dpHandler(t, gw, "")

	resp, body := get(t, h, "/datapoints")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body,
		`<h1>Datapoints</h1>`, `Showing 1–50 of 101 datapoints`, `Page 1 of 3`,
		`rel="next" href="/datapoints?page=2"`, `data-refresh-url="/fragments/datapoints"`,
		`<th scope="col">Last update</th>`, `<form class="dp-search" method="get" role="search"`,
		`<label class="sr-only" for="dp-q">`,
	)
	if strings.Contains(body, `rel="prev"`) || strings.Count(body, `<th scope="row"`) != 50 {
		t.Errorf("first page: %d rows", strings.Count(body, `<th scope="row"`))
	}

	_, body = get(t, h, "/datapoints?page=3")
	assertContains(t, body, `Showing 101–101 of 101 datapoints`, `rel="prev" href="/datapoints?page=2"`)

	_, body = get(t, h, "/datapoints?page=900&q=")
	assertContains(t, body, `Page 3 of 3`)
	_, body = get(t, h, "/datapoints?page=abc")
	assertContains(t, body, `Page 1 of 3`)

	// The search state is in the URL and carried to the detail pages.
	_, body = get(t, h, "/datapoints?q=Kitchen+temperature&page=1")
	assertContains(t, body,
		`value="Kitchen temperature"`, `matches`, `21.4`+"\u00a0°C", `9.001`,
		`href="/datapoints/`+kitchenID+`?q=Kitchen+temperature"`,
		`data-refresh-url="/fragments/datapoints?q=Kitchen+temperature"`,
		`>Clear</a>`,
	)
}

func TestDatapointListShowsMissingValueAsMissing(t *testing.T) {
	gw := gatewaytest.New(t)
	h := dpHandler(t, gw, "")

	_, body := get(t, h, "/datapoints?q=garage")
	assertContains(t, body, `Garage door status`, `No current value`)
	for _, bad := range []string{">Open<", ">Closed<", ">0<", ">Off<"} {
		if strings.Contains(body, bad) {
			t.Errorf("a datapoint without state shows %q", bad)
		}
	}

	_, body = get(t, h, "/datapoints?q=hallway+motion")
	assertContains(t, body, `DPT changed`)
}

func TestDatapointListWithoutMatch(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	_, body := get(t, h, "/datapoints?q=zzz")
	assertContains(t, body, `No datapoints match “zzz”.`, `Clear the search`)
}

func TestDatapointListEscapesGatewayAndQueryText(t *testing.T) {
	h := sourceHandler(t, "/viewer", resource(`a/b"<c>`, `<img src=x onerror=alert(1)>`, `<b>1</b>`, `"><i>`))

	_, body := get(t, h, `/viewer/datapoints?q=%22%3E%3Cscript%3Ealert(1)%3C/script%3E`)
	for _, bad := range []string{"<img src=x", "<b>1</b>", "<script>alert", "<i>"} {
		if strings.Contains(body, bad) {
			t.Errorf("unescaped %q in the no-match page", bad)
		}
	}

	_, body = get(t, h, `/viewer/datapoints`)
	for _, bad := range []string{"<img src=x", "<b>1</b>", "<i>"} {
		if strings.Contains(body, bad) {
			t.Errorf("unescaped %q in the list", bad)
		}
	}
	assertContains(t, body, `&lt;img src=x onerror=alert(1)&gt;`)
}

func TestDatapointListUnderBasePath(t *testing.T) {
	h := sourceHandler(t, "/viewer", resource("a/b c", "Hall", "1/1/1", "1.001"))

	_, body := get(t, h, "/viewer/datapoints?q=hall")
	assertContains(t, body,
		`href="/viewer/datapoints/a%2Fb%20c?q=hall"`,
		`data-refresh-url="/viewer/fragments/datapoints?q=hall"`,
		`action="/viewer/datapoints"`, `href="/viewer/datapoints">Clear</a>`,
	)
}

func TestDatapointListNeverClaimsNoMatchWhenIncomplete(t *testing.T) {
	cat := stubCatalog{snap: datapoints.Snapshot{
		Total: 2500, Err: &gateway.Error{Kind: gateway.KindServer}, Fetched: fixtureNow,
		Items: []datapoints.Datapoint{{ID: "1", Title: "Hall"}},
	}}
	h := catalogHandler(t, "", cat)

	_, body := get(t, h, "/datapoints?q=zzz")
	assertContains(t, body, `Search results possibly incomplete`, `Only 1 of 2,500 datapoints could be read.`,
		`No match among the datapoints read so far.`, `data-refresh-now="datapoints"`)
	if strings.Contains(body, "No datapoints match") {
		t.Error("an incomplete list says there is no match")
	}

	_, body = get(t, h, "/datapoints")
	assertContains(t, body, `The list is possibly incomplete`, `so far`)
}

func TestDatapointListKeepsOlderListAfterFailedRefresh(t *testing.T) {
	cat := stubCatalog{snap: datapoints.Snapshot{
		Complete: true, Total: 1, Fetched: fixtureNow, Err: &gateway.Error{Kind: gateway.KindServer},
		Items: []datapoints.Datapoint{{ID: "1", Title: "Hall"}},
	}}
	_, body := get(t, catalogHandler(t, "", cat), "/fragments/datapoints")
	assertContains(t, body, `The list could not be refreshed`, `Showing the list from`, `12:00:00`, `Hall`)
}

func TestDatapointListStates(t *testing.T) {
	tests := map[string]struct {
		snap datapoints.Snapshot
		want []string
	}{
		"loading": {
			datapoints.Snapshot{Pending: true, Scanning: true, Loaded: 1000, Expected: 4200},
			[]string{`Loaded 1,000 of 4,200 datapoints.`, `<progress value="1000" max="4200">`, `data-pending`},
		},
		"failed": {
			datapoints.Snapshot{Err: &gateway.Error{Kind: gateway.KindServer}},
			[]string{`Not available`, `data-refresh-now="datapoints"`},
		},
		"changed": {
			datapoints.Snapshot{Err: datapoints.ErrChanged},
			[]string{`The datapoints changed while they were read.`},
		},
		"empty gateway": {
			datapoints.Snapshot{Complete: true, Fetched: fixtureNow},
			[]string{`The gateway has no datapoints.`},
		},
		"empty gateway, refresh failed": {
			datapoints.Snapshot{Complete: true, Fetched: fixtureNow, Err: &gateway.Error{Kind: gateway.KindServer}},
			[]string{`The list could not be refreshed`, `The gateway had no datapoints.`, `data-refresh-now="datapoints"`},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, body := get(t, catalogHandler(t, "", stubCatalog{snap: tt.snap}), "/fragments/datapoints")
			assertContains(t, body, tt.want...)
		})
	}
}

func TestDatapointListWithoutGateway(t *testing.T) {
	resp, body := get(t, newTestHandler(t, "", time.UTC), "/datapoints")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body, `<h1>Datapoints</h1>`, `Not available`)
}

func TestDatapointDetail(t *testing.T) {
	gw := gatewaytest.New(t)
	h := dpHandler(t, gw, "/viewer")

	resp, body := get(t, h, "/viewer/datapoints/"+kitchenID+"?q=kitchen&page=2")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body,
		`<h1>Kitchen temperature</h1>`, `Group address 2/0/1`,
		`21.4`+"\u00a0°C", `Value as sent by the gateway:`, `18 Dec 2026, 07:29:01 UTC`,
		// The breadcrumb restores the list as the user left it.
		`<a href="/viewer/datapoints?page=2&amp;q=kitchen">Datapoints</a>`, `<span id="crumb-current" aria-current="page">Kitchen temperature</span>`,
		`Resource ID`, kitchenID, `Datapoint ID`, `GA-3`, `>DPT<`, `9.001`, `Not available`,
		`Assignment not available`, `Nothing is derived from group addresses or names.`,
		`data-refresh-url="/viewer/fragments/datapoints/`+kitchenID+`?page=2&amp;q=kitchen"`,
		`data-refresh-now="datapoint"`, `History`,
	)
	if n := gw.Count("GET /api/v2/datapoints/" + kitchenID); n != 1 {
		t.Errorf("detail reads = %d", n)
	}
}

func TestDatapointDetailWithoutState(t *testing.T) {
	_, body := get(t, dpHandler(t, gatewaytest.New(t), ""), "/datapoints/"+garageID)
	assertContains(t, body, `<h1>Garage door status</h1>`, `No current value`, `The gateway has no state for this datapoint yet.`)
	for _, bad := range []string{"Open", "Closed", "Not interpreted"} {
		if strings.Contains(body, ">"+bad) {
			t.Errorf("shows %q for a datapoint without state", bad)
		}
	}
}

func TestDatapointDetailDoesNotInterpretAChangedDPT(t *testing.T) {
	_, body := get(t, dpHandler(t, gatewaytest.New(t), ""), "/datapoints/"+motionID)
	// The value as captured, 0, not a label of today's DPT 1.001.
	assertContains(t, body, `<p class="dp-big">0</p>`, `captured as DPT 1.018`, `not interpreted`, `DPT at capture`, `1.018`)
}

func TestDatapointDetailNotFound(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	resp, body := get(t, h, "/datapoints/no-such-id?q=hall&page=3")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %s, want 404", resp.Status)
	}
	assertContains(t, body, `<h1>Datapoint not found</h1>`, `href="/datapoints?page=3&amp;q=hall">Back to the datapoints`)
}

func TestDatapointDetailFailureStaysInsideThePage(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Always("GET /api/v2/datapoints/"+kitchenID, gatewaytest.Respond(503))
	h := dpHandler(t, gw, "")

	resp, body := get(t, h, "/datapoints/"+kitchenID)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %s", resp.Status)
	}
	assertContains(t, body, `<h1>Datapoint</h1>`, `Not available`, `data-refresh-now="datapoint"`)
	if strings.Contains(body, "SQLITE") {
		t.Error("gateway details leak")
	}
}

func TestDatapointDetailEscapesText(t *testing.T) {
	cat := stubCatalog{dp: datapoints.Datapoint{
		ID: "x", Title: `<script>alert(1)</script>`, GA: "<b>", DPT: "16.000", HasState: true,
		Value: json.RawMessage(`"<img src=x onerror=alert(1)>"`),
	}}
	_, body := get(t, catalogHandler(t, "", cat), "/datapoints/x")
	for _, bad := range []string{"<script>alert", "<img src=x", "<b>"} {
		if strings.Contains(body, bad) {
			t.Errorf("unescaped %q", bad)
		}
	}
}

func TestDatapointFragmentsRequireSignIn(t *testing.T) {
	srv, _ := authServer(t, "")
	client := browser(t)
	for _, path := range []string{"/fragments/datapoints", "/fragments/datapoints/abc", "/fragments/datapoints/abc/history", "/datapoints/abc", "/fragments/functions", "/fragments/functions/abc", "/functions/abc", "/fragments/locations", "/fragments/locations/abc", "/locations/abc", "/devices", "/fragments/devices", "/fragments/devices/abc", "/devices/abc"} {
		resp, _ := fetch(t, client, http.MethodGet, srv.URL+path, nil, map[string]string{"HX-Request": "true"})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without session: %s", path, resp.Status)
		}
	}
}

// stubCatalog serves fixed data.
type stubCatalog struct {
	snap datapoints.Snapshot
	dp   datapoints.Datapoint
	err  error
}

func (s stubCatalog) Snapshot(context.Context, bool) datapoints.Snapshot { return s.snap }

func (s stubCatalog) Get(context.Context, string) (datapoints.Datapoint, time.Time, error) {
	return s.dp, fixtureNow, s.err
}

func catalogHandler(t *testing.T, basePath string, cat Catalog) http.Handler {
	t.Helper()
	return NewHandler(Dependencies{
		Version:    "test",
		BasePath:   basePath,
		Location:   time.UTC,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:        func() time.Time { return fixtureNow },
		Datapoints: cat,
	})
}

// rawSource serves fixed resources to the real datapoint service.
type rawSource struct{ resources []gateway.Resource }

func (s rawSource) EachPage(_ context.Context, _ string, _ url.Values, _ int, fn func(*gateway.Collection) error) error {
	return fn(&gateway.Collection{Data: s.resources, Page: &gateway.CollectionMeta{Size: 1000, Total: len(s.resources)}})
}

func (rawSource) GetResource(context.Context, string, url.Values) (*gateway.Document, error) {
	return nil, &gateway.Error{Kind: gateway.KindNotFound}
}

func resource(id, title, ga, dpt string) gateway.Resource {
	attrs, _ := json.Marshal(map[string]any{"title": title})
	meta, _ := json.Marshal(map[string]any{"ga": ga, "dpt": dpt})
	return gateway.Resource{ID: id, Type: "datapoint", Attributes: attrs, Meta: meta}
}

func sourceHandler(t *testing.T, basePath string, resources ...gateway.Resource) http.Handler {
	t.Helper()
	return catalogHandler(t, basePath, datapoints.New(rawSource{resources}, datapoints.Config{Now: func() time.Time { return fixtureNow }}))
}

func TestDatapointDetailNotFoundIsAPageThatDoesNotPoll(t *testing.T) {
	resp, body := get(t, dpHandler(t, gatewaytest.New(t), ""), "/datapoints/no-such-id")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %s", resp.Status)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/html; charset=utf-8" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("headers: Content-Type %q, Cache-Control %q", ct, resp.Header.Get("Cache-Control"))
	}
	if strings.Contains(body, `data-refresh-url="/fragments/datapoints/`) {
		t.Error("the not-found page polls the gateway")
	}
}

func TestDatapointDetailRedirectsToTheResourceID(t *testing.T) {
	// The gateway also finds a datapoint by datapointId or group address.
	cat := stubCatalog{dp: datapoints.Datapoint{ID: "canonical id", Title: "Hall", HasState: true}}
	resp, _ := get(t, catalogHandler(t, "/viewer", cat), "/viewer/datapoints/GA-3?q=hall&page=2")
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %s, want 302", resp.Status)
	}
	if loc := resp.Header.Get("Location"); loc != "/viewer/datapoints/canonical%20id?page=2&q=hall" {
		t.Errorf("Location = %q", loc)
	}
}

func TestDatapointFragmentRenamesThePageOnceRead(t *testing.T) {
	_, body := get(t, dpHandler(t, gatewaytest.New(t), ""), "/fragments/datapoints/"+kitchenID)
	assertContains(t, body,
		`<div id="dp-heading" hx-swap-oob="true">`, `<h1>Kitchen temperature</h1>`,
		`<span id="crumb-current" aria-current="page" hx-swap-oob="true">Kitchen temperature</span>`,
		`<title>Kitchen temperature · Semantic KNX Viewer</title>`,
	)

	gw := gatewaytest.New(t)
	gw.Always("GET /api/v2/datapoints/"+kitchenID, gatewaytest.Respond(503))
	_, failed := get(t, dpHandler(t, gw, ""), "/fragments/datapoints/"+kitchenID)
	if strings.Contains(failed, "hx-swap-oob") || strings.Contains(failed, "<title>") {
		t.Error("a failed read replaces the heading")
	}
}

func TestDatapointRowWithValueButNoTimestamp(t *testing.T) {
	dp := resource("a", "Hall", "1/1/1", "1.001")
	dp.Attributes = []byte(`{"title":"Hall","value":"1"}`)
	_, body := get(t, sourceHandler(t, "", dp), "/fragments/datapoints")
	assertContains(t, body, `<td data-label="Last update"><span class="dp-none">Not available</span>`)
}

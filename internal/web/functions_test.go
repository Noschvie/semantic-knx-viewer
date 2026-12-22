// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

const (
	// The first function of the fixture, "Etage": two datapoints of the
	// datapoint list and one that is not in it.
	etageID = "f0000000-0001-4000-8000-000000000001"
	// "Licht Wohnen"
	lichtID = "f0000000-0002-4000-8000-000000000002"
)

func TestFunctionListShowsNameCountAndInternalID(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "/viewer")
	resp, body := get(t, h, "/viewer/functions")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body,
		`<h1>Functions</h1>`, `Showing 1–4 of 4 functions`,
		`<th scope="col">Datapoints</th>`, `<th scope="col">Internal ID</th>`,
		`<th scope="row" data-label="Name"><a href="/viewer/functions/`+etageID+`">Etage</a></th>`,
		`<td data-label="Datapoints">2</td>`, `F-100`,
		`<label class="sr-only" for="fn-q">`, `data-refresh-url="/viewer/fragments/functions"`,
	)
	if n := strings.Count(body, `<th scope="row"`); n != 4 {
		t.Errorf("rows = %d, want 4", n)
	}
	// sorted by name
	if strings.Index(body, "Etage") > strings.Index(body, "Jalousie Wohnen") || strings.Index(body, "Jalousie Wohnen") > strings.Index(body, "Licht Küche") {
		t.Error("the list is not sorted by name")
	}
}

func TestFunctionListSearchStateIsInTheURL(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	_, body := get(t, h, "/functions?q=LICHT")
	assertContains(t, body,
		`value="LICHT"`, `Showing 1–2 of 2 matches`, `>Clear</a>`,
		`href="/functions/`+lichtID+`?q=LICHT"`,
		`data-refresh-url="/fragments/functions?q=LICHT"`,
	)
	// by internal ID, which the user sees in the table
	_, body = get(t, h, "/functions?q=f-101")
	assertContains(t, body, `Showing 1–1 of 1 matches`, `Licht Wohnen`)

	_, body = get(t, h, "/functions?q=nothing")
	assertContains(t, body, `No functions match “nothing”.`, `Clear the search`)
}

func TestFunctionDetail(t *testing.T) {
	gw := gatewaytest.New(t)
	h := dpHandler(t, gw, "/viewer")
	resp, body := get(t, h, "/viewer/functions/"+etageID+"?q=eta&page=2")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	ids := gw.DatapointIDs()
	assertContains(t, body,
		`<h1>Etage</h1>`, `Function F-100`,
		// the breadcrumb restores the list as the user left it
		`<a href="/viewer/functions?page=2&amp;q=eta">Functions</a>`, `<span id="crumb-current" aria-current="page">Etage</span>`,
		`Resource ID`, etageID, `Internal ID`, `F-100`, `>Datapoints<`, `3 datapoints listed by the gateway.`,
		// resolved against the datapoint list
		`<a href="/viewer/datapoints/`+ids[0]+`">Living room light</a>`, `1/1/1`, `1.001`,
		`<a href="/viewer/datapoints/`+ids[1]+`">Living room dimming value</a>`,
		// not in the list: the title the gateway delivers, no link
		`Not in the datapoint list`, `GA-999`,
		`Assignment not available`,
		`data-refresh-url="/viewer/fragments/functions/`+etageID+`?page=2&amp;q=eta"`, `data-refresh-now="function"`,
	)
	if strings.Contains(body, gatewaytest.UnresolvedDatapointID) {
		t.Error("an unresolved datapoint must not be linked")
	}
	if n := gw.Count("GET /api/v2/functions/" + etageID + "/datapoints"); n != 1 {
		t.Errorf("datapoint reads = %d, want 1", n)
	}
	// every view reads the relation again: it is not cached
	get(t, h, "/viewer/functions/"+etageID)
	if n := gw.Count("GET /api/v2/functions/" + etageID + "/datapoints"); n != 2 {
		t.Errorf("datapoint reads after the second view = %d, want 2", n)
	}
}

func TestFunctionDetailNotFound(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	resp, body := get(t, h, "/functions/no-such-id?q=eta&page=3")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %s, want 404", resp.Status)
	}
	assertContains(t, body, `<h1>Function not found</h1>`, `href="/functions?page=3&amp;q=eta">Back to the functions`)
	if strings.Contains(body, `id="function-live" data-refresh-url`) {
		t.Error("a function that is not found must not poll")
	}
}

func TestFunctionDetailKeepsTheRestWhenTheDatapointsFail(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Always("GET /api/v2/functions/"+etageID+"/datapoints", gatewaytest.Respond(503))
	h := dpHandler(t, gw, "")
	resp, body := get(t, h, "/functions/"+etageID)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %s", resp.Status)
	}
	assertContains(t, body, `<h1>Etage</h1>`, `Not available`, `data-refresh-now="function"`, `Assignment not available`)
	if strings.Contains(body, "SQLITE") {
		t.Error("gateway details leak")
	}
}

func TestFunctionDetailLocationFailureIsNotAvailable(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Always("GET /api/v2/functions/"+etageID+"/location", gatewaytest.Respond(404))
	_, body := get(t, dpHandler(t, gw, ""), "/functions/"+etageID)
	assertContains(t, body, `Assignment not available`, `Living room light`)

	gw.Always("GET /api/v2/functions/"+etageID+"/location", gatewaytest.Respond(503))
	_, body = get(t, dpHandler(t, gw, ""), "/functions/"+etageID)
	assertContains(t, body, `The location could not be read.`, `Living room light`)
}

func TestFunctionFragmentRenamesThePageOnceRead(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	_, body := get(t, h, "/fragments/functions/"+etageID)
	assertContains(t, body, `id="fn-heading" hx-swap-oob="true"`, `<h1>Etage</h1>`,
		`<span id="crumb-current" aria-current="page" hx-swap-oob="true">Etage</span>`, `<title>Etage · Semantic KNX Viewer</title>`)

	_, body = get(t, h, "/fragments/functions/no-such-id")
	if strings.Contains(body, "hx-swap-oob") {
		t.Error("a function that was not found must not rename the page")
	}
}

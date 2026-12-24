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
	// The locations of the fixture: the building, its ground floor, and the
	// two rooms named "Bad" (one on each floor).
	hausID        = "10c00000-0001-4000-8000-000000000001"
	erdgeschossID = "10c00000-0002-4000-8000-000000000002"
	badEGID       = "10c00000-0006-4000-8000-000000000006"
	badOGID       = "10c00000-0008-4000-8000-000000000008"
	flurID        = "10c00000-0009-4000-8000-000000000009"
)

func TestLocationTreeShowsTheHierarchy(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "/viewer")
	resp, body := get(t, h, "/viewer/locations")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body,
		`<h1>Locations</h1>`, `9 locations`,
		`<label class="sr-only" for="loc-q">`, `data-refresh-url="/viewer/fragments/locations"`,
		`id="tree-expand-all"`, `id="tree-collapse-all"`,
		`<a class="tree-name" href="/viewer/locations/`+hausID+`">Haus</a>`,
		`<span class="tree-kind">Building</span>`, `<span class="tree-kind">Floor</span>`, `<span class="tree-kind">Room</span>`,
		`2 children`, `3 children`, `No children`,
		// the two rooms with the same name are told apart by their path
		`<span class="tree-where">in Haus / Erdgeschoss</span>`, `<span class="tree-where">in Haus / Obergeschoss</span>`,
	)
	if strings.Contains(body, `Position unknown`) || strings.Contains(body, `possibly incomplete`) {
		t.Error("a complete tree carries no note")
	}
	// the top level is open, the floors are closed
	if n := strings.Count(body, `aria-expanded="true"`); n != 1 {
		t.Errorf("open nodes = %d, want 1", n)
	}
	if n := strings.Count(body, `aria-expanded="false"`); n != 2 {
		t.Errorf("closed nodes = %d, want 2", n)
	}
	if n := strings.Count(body, `class="tree-children" hidden`); n != 2 {
		t.Errorf("hidden lists = %d, want 2", n)
	}
	if strings.Index(body, ">Erdgeschoss<") > strings.Index(body, ">Obergeschoss<") {
		t.Error("the floors are not sorted by name")
	}
}

func TestLocationTreeSearchKeepsTheAncestors(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	_, body := get(t, h, "/locations?q=BAD")
	assertContains(t, body,
		`value="BAD"`, `2 matches of 9 locations`, `>Clear</a>`,
		`<mark class="tree-hit">Bad</mark>`, `href="/locations/`+badEGID+`?q=BAD"`,
		`data-refresh-url="/fragments/locations?q=BAD"`,
	)
	// the ancestors stay, expanded; the other rooms are gone
	if n := strings.Count(body, `aria-expanded="true"`); n != 3 {
		t.Errorf("open nodes = %d, want 3 (the building and both floors)", n)
	}
	for _, gone := range []string{"Flur", "Küche", "Wohnen", "Schlafzimmer"} {
		if strings.Contains(body, gone) {
			t.Errorf("%s does not match but is shown", gone)
		}
	}

	_, body = get(t, h, "/locations?q=nothing")
	assertContains(t, body, `No locations match “nothing”.`, `Clear the search`)
	if strings.Contains(body, `class="tree-list"`) {
		t.Error("a search without a match shows a tree")
	}
}

func TestLocationTreeOpensAtTheNode(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	_, body := get(t, h, "/locations?node="+badOGID)
	assertContains(t, body, `data-refresh-url="/fragments/locations?node=`+badOGID+`"`, `aria-current="true"`)
	// the building and the first floor above the node are open; the ground floor is not
	if n := strings.Count(body, `aria-expanded="true"`); n != 2 {
		t.Errorf("open nodes = %d, want 2", n)
	}
	_, body = get(t, h, "/locations?node=unknown")
	if strings.Contains(body, `aria-current="true"`) {
		t.Error("an unknown node is marked")
	}
}

func TestLocationTreeShowsAFailedChildrenRead(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Always("GET /api/v2/locations/"+erdgeschossID+"/childlocations", gatewaytest.Respond(503))
	h := dpHandler(t, gw, "")
	resp, body := get(t, h, "/locations")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body,
		`The tree is possibly incomplete`, `The children of 1 location could not be read.`,
		`data-refresh-now="locations"`, `Children not available`,
		// the rooms are still placed: the gateway tells their parent
		`Wohnen`, `Küche`,
	)
	if strings.Contains(body, `Position unknown`) {
		t.Error("the rooms were placed through their parent")
	}
}

func TestLocationTreeListsUnplacedLocations(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Always("GET /api/v2/locations/"+erdgeschossID+"/childlocations", gatewaytest.Respond(503))
	gw.Always("GET /api/v2/locations/10c00000-0004-4000-8000-000000000004/parentlocation", gatewaytest.Respond(503))
	_, body := get(t, dpHandler(t, gw, ""), "/locations")
	assertContains(t, body, `Position unknown`, `The position of 1 location could not be determined.`)
}

func TestLocationTreeFailureIsNotAvailable(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Always("GET /api/v2/locations", gatewaytest.Respond(503))
	_, body := get(t, dpHandler(t, gw, ""), "/locations")
	assertContains(t, body, `Not available`, `data-refresh-now="locations"`)
	if strings.Contains(body, `class="tree-list"`) {
		t.Error("a failed read shows a tree")
	}
}

func TestLocationDetail(t *testing.T) {
	gw := gatewaytest.New(t)
	h := dpHandler(t, gw, "/viewer")
	resp, body := get(t, h, "/viewer/locations/"+badOGID+"?q=bad")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body,
		`<h1>Bad</h1>`, `Room haus_8_bad`,
		// the breadcrumb leads over the ancestors and back to the tree at this node
		`<a href="/viewer/locations?node=`+badOGID+`&amp;q=bad">Locations</a>`,
		`<a href="/viewer/locations/`+hausID+`?q=bad">Haus</a>`,
		`<span id="crumb-current" aria-current="page">Bad</span>`,
		`Resource ID`, badOGID, `Internal ID`, `haus_8_bad`, `>Kind<`, `>Room<`,
		`<span class="loc-path">`, `No child locations.`,
		`Assignment not available`,
		`data-refresh-url="/viewer/fragments/locations/`+badOGID+`?q=bad"`, `data-refresh-now="location"`,
	)
	if n := strings.Count(body, `Assignment not available`); n != 2 {
		t.Errorf("assignment notes = %d, want 2 (devices and functions)", n)
	}

	_, body = get(t, h, "/viewer/locations/"+erdgeschossID)
	assertContains(t, body, `3 child locations.`, `<a href="/viewer/locations/`+badEGID+`">Bad</a>`, `Küche`, `Wohnen`)

	// every view reads the location again: it is not cached
	before := gw.Count("GET /api/v2/locations/" + badOGID)
	get(t, h, "/viewer/locations/"+badOGID)
	if gw.Count("GET /api/v2/locations/"+badOGID) != before+1 {
		t.Error("the location was not read again")
	}
}

func TestLocationDetailNotFound(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	resp, body := get(t, h, "/locations/no-such-id?q=bad")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %s, want 404", resp.Status)
	}
	assertContains(t, body, `<h1>Location not found</h1>`, `href="/locations?q=bad">Back to the locations`)
	if strings.Contains(body, `id="location-live" data-refresh-url`) {
		t.Error("a location that is not found must not poll")
	}
}

func TestLocationDetailKeepsTheRestWhenTheChildrenFail(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Always("GET /api/v2/locations/"+erdgeschossID+"/childlocations", gatewaytest.Respond(503))
	resp, body := get(t, dpHandler(t, gw, ""), "/locations/"+erdgeschossID)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %s", resp.Status)
	}
	assertContains(t, body, `<h1>Erdgeschoss</h1>`, `Not available`, `data-refresh-now="location"`, `Assignment not available`)
}

func TestLocationDetailOfAnUnplacedLocation(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Always("GET /api/v2/locations/"+erdgeschossID+"/childlocations", gatewaytest.Respond(503))
	gw.Always("GET /api/v2/locations/"+badEGID+"/parentlocation", gatewaytest.Respond(503))
	_, body := get(t, dpHandler(t, gw, ""), "/locations/"+badEGID)
	assertContains(t, body, `<h1>Bad</h1>`, `Position unknown`)
	if strings.Contains(body, `<span class="loc-path">`) {
		t.Error("a location of unknown position shows a path")
	}
}

func TestLocationFragmentRenamesThePageOnceRead(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	_, body := get(t, h, "/fragments/locations/"+flurID)
	assertContains(t, body, `id="loc-heading" hx-swap-oob="true"`, `<h1>Flur</h1>`,
		`<span id="crumb-current" aria-current="page" hx-swap-oob="true">Flur</span>`, `<title>Flur · Semantic KNX Viewer</title>`)

	_, body = get(t, h, "/fragments/locations/no-such-id")
	if strings.Contains(body, "hx-swap-oob") {
		t.Error("a location that was not found must not rename the page")
	}
}

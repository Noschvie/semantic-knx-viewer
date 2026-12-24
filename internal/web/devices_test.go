// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

const (
	// "BM OG Gang" has the address 1.1.23, "Dimmaktor 1" 1.1.2 with an
	// order and a serial number, "Taster Küche" has 1.1.3.
	gangID     = "d0000000-0001-4000-8000-000000000001"
	dimmerID   = "d0000000-0002-4000-8000-000000000002"
	tasterKuID = "d0000000-0003-4000-8000-000000000003"
)

func TestDeviceListIsSortedByAddressNumerically(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "/viewer")
	resp, body := get(t, h, "/viewer/devices")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body,
		`<h1>Devices</h1>`, `Showing 1–6 of 6 devices`,
		`<th scope="col">Individual address</th>`, `<th scope="col">Manufacturer</th>`, `<th scope="col">Status</th>`, `<th scope="col">Medium</th>`,
		`<th scope="row" data-label="Name"><a href="/viewer/devices/`+dimmerID+`">Dimmaktor 1</a></th>`,
		`1.1.2`, `MDT`, `Tested`, `Twisted Pair`,
		`<label class="sr-only" for="dev-q">Search devices</label>`, `data-refresh-url="/viewer/fragments/devices"`,
	)
	if n := strings.Count(body, `<th scope="row"`); n != 6 {
		t.Errorf("rows = %d, want 6", n)
	}
	// 1.1.23 comes after 1.1.6, which text order would not do
	if strings.Index(body, "Binäreingang") > strings.Index(body, "BM OG Gang") || strings.Index(body, "Dimmaktor 1") > strings.Index(body, "Binäreingang") {
		t.Error("the list is not sorted by address")
	}
}

func TestDeviceSearchMatchesAddressManufacturerAndSerialNumber(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	_, body := get(t, h, "/devices?q=mdt")
	assertContains(t, body, `value="mdt"`, `Showing 1–2 of 2 matches`, `href="/devices/`+dimmerID+`?q=mdt"`,
		`data-refresh-url="/fragments/devices?q=mdt"`, `>Clear</a>`)

	for query, want := range map[string]string{
		"1.1.23":   "BM OG Gang",
		"0004ab12": "Dimmaktor 1",
		"AKD-0424": "Dimmaktor 1",
		"DI-3":     "Taster Küche",
		"gira":     "Taster Wohnen",
	} {
		_, body = get(t, h, "/devices?q="+query)
		assertContains(t, body, `Showing 1–1 of 1 matches`, want)
	}

	_, body = get(t, h, "/devices?q=nothing")
	assertContains(t, body, `No devices match “nothing”.`, `Clear the search`)
}

func TestDeviceDetail(t *testing.T) {
	gw := gatewaytest.New(t)
	h := dpHandler(t, gw, "/viewer")
	resp, body := get(t, h, "/viewer/devices/"+dimmerID+"?q=mdt&page=2")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	assertContains(t, body,
		`<h1>Dimmaktor 1</h1>`, `Device 1.1.2`,
		`<a href="/viewer/devices?page=2&amp;q=mdt">Devices</a>`, `<span id="crumb-current" aria-current="page">Dimmaktor 1</span>`,
		`Individual address`, `Manufacturer`, `MDT`, `Order number`, `AKD-0424.02`, `Serial number`, `0004AB12`,
		`Medium`, `Twisted Pair`, `Status`, `Tested`, `Internal ID`, `DI-2`, `Resource ID`, dimmerID,
		`Assignment not available`,
		`data-refresh-url="/viewer/fragments/devices/`+dimmerID+`?page=2&amp;q=mdt"`, `data-refresh-now="device"`,
	)
	// what the gateway does not deliver is said so
	_, body = get(t, h, "/viewer/devices/"+gangID)
	assertContains(t, body, `<dt>Serial number</dt><dd>Not available</dd>`, `<dt>Order number</dt><dd>Not available</dd>`)

	// the relations are read on every view; this gateway does not know them
	for _, route := range []string{"location", "datapoints"} {
		if n := gw.Count("GET /api/v2/devices/" + dimmerID + "/" + route); n != 1 {
			t.Errorf("%s was read %d times, want 1", route, n)
		}
	}
}

func TestDeviceDetailNotFound(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	resp, body := get(t, h, "/devices/no-such-id?q=eta&page=3")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %s, want 404", resp.Status)
	}
	assertContains(t, body, `<h1>Device not found</h1>`, `href="/devices?page=3&amp;q=eta">Back to the devices`)
	if strings.Contains(body, `id="device-live" data-refresh-url`) {
		t.Error("a device that is not found must not poll")
	}
}

func TestDeviceDetailFailureShowsAProblemWithoutDetails(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Always("GET /api/v2/devices/"+dimmerID, gatewaytest.Respond(503))
	resp, body := get(t, dpHandler(t, gw, ""), "/devices/"+dimmerID)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %s", resp.Status)
	}
	assertContains(t, body, `Not available`, `data-refresh-now="device"`)
	if strings.Contains(body, "SQLITE") {
		t.Error("gateway details leak")
	}
}

func TestDeviceFragmentRenamesThePageOnceRead(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	_, body := get(t, h, "/fragments/devices/"+dimmerID)
	assertContains(t, body, `id="dev-heading" hx-swap-oob="true"`, `<h1>Dimmaktor 1</h1>`,
		`<span id="crumb-current" aria-current="page" hx-swap-oob="true">Dimmaktor 1</span>`, `<title>Dimmaktor 1 · Semantic KNX Viewer</title>`)

	_, body = get(t, h, "/fragments/devices/no-such-id")
	if strings.Contains(body, "hx-swap-oob") {
		t.Error("a device that was not found must not rename the page")
	}
}

func TestDeviceListFailureAndRetry(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Script("GET /api/v2/devices", gatewaytest.Respond(503))
	h := dpHandler(t, gw, "")

	_, body := get(t, h, "/devices")
	assertContains(t, body, `Not available`, `data-refresh-now="devices"`)
	// the other areas are independent
	_, other := get(t, h, "/locations")
	assertContains(t, other, "9 locations")

	// Retry is the forced fragment; a failed read may be repeated after 2 s
	time.Sleep(2100 * time.Millisecond)
	_, again := get(t, h, "/fragments/devices?force=1")
	assertContains(t, again, "Showing 1–6 of 6 devices")
	if strings.Contains(again, "Not available") {
		t.Error("the retry still fails")
	}
}

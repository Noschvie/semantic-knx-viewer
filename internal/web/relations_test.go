// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"strings"
	"testing"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

const (
	wohnenID = "10c00000-0004-4000-8000-000000000004"
	binaerID = "d0000000-0006-4000-8000-000000000006"
)

func TestRelationsOnTheLocationPage(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithRelations())
	h := dpHandler(t, gw, "/viewer")

	_, body := get(t, h, "/viewer/locations/"+wohnenID)
	assertContains(t, body,
		`2 devices.`, `<a href="/viewer/devices/`+dimmerID+`">Dimmaktor 1</a>`, `<a href="/viewer/devices/`+gangID+`">BM OG Gang</a>`, `1.1.2`,
		`2 functions.`, `<a href="/viewer/functions/`+lichtID+`">Licht Wohnen</a>`, `Jalousie Wohnen`,
	)
	if strings.Contains(body, `Assignment not available`) {
		t.Error("the relations are available")
	}

	// a location without a device or a function, on a gateway that delivers them
	_, body = get(t, h, "/viewer/locations/"+flurID)
	assertContains(t, body, `No devices.`, `No functions.`)
}

func TestRelationsOnTheLocationPageOfAnOldGateway(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	_, body := get(t, h, "/locations/"+wohnenID)
	if n := strings.Count(body, `Assignment not available`); n != 2 {
		t.Errorf("assignment notes = %d, want 2", n)
	}
	if strings.Contains(body, `No devices.`) {
		t.Error("an empty list of an old gateway must not claim there is no device")
	}
}

func TestRelationsOnTheDevicePage(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithRelations())
	h := dpHandler(t, gw, "/viewer")
	ids := gw.DatapointIDs()

	_, body := get(t, h, "/viewer/devices/"+dimmerID)
	assertContains(t, body,
		`<a href="/viewer/locations/`+hausID+`">Haus</a>`, `<a href="/viewer/locations/`+wohnenID+`">Wohnen</a>`,
		`2 datapoints listed by the gateway.`, `<a href="/viewer/datapoints/`+ids[2]+`">`,
	)

	// no location: the gateway answers null
	_, body = get(t, h, "/viewer/devices/"+binaerID)
	assertContains(t, body, `Assignment not available`, `The gateway lists no datapoints for this device.`)
}

func TestDevicePageKeepsTheRestWhenARelationFails(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithRelations())
	gw.Always("GET /api/v2/devices/"+dimmerID+"/datapoints", gatewaytest.Respond(503))
	resp, body := get(t, dpHandler(t, gw, ""), "/devices/"+dimmerID)
	if resp.StatusCode != 200 {
		t.Errorf("status = %s", resp.Status)
	}
	assertContains(t, body, `<h1>Dimmaktor 1</h1>`, `Not available`, `Wohnen`, `data-refresh-now="device"`)
}

func TestRelationsOnTheFunctionPage(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t, gatewaytest.WithRelations()), "/viewer")
	_, body := get(t, h, "/viewer/functions/"+lichtID)
	assertContains(t, body, `<a href="/viewer/locations/`+hausID+`">Haus</a>`, `<a href="/viewer/locations/`+wohnenID+`">Wohnen</a>`)

	_, body = get(t, h, "/viewer/functions/"+etageID)
	assertContains(t, body, `Assignment not available`)
}

func TestSemanticContextOfADatapoint(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithRelations())
	h := dpHandler(t, gw, "/viewer")
	ids := gw.DatapointIDs()

	_, body := get(t, h, "/viewer/datapoints/"+ids[2])
	assertContains(t, body,
		`Semantic context`, `<a href="/viewer/devices/`+dimmerID+`">Dimmaktor 1</a>`,
		`<a href="/viewer/functions/`+lichtID+`">Licht Wohnen</a>`, `Licht Küche`,
		`the one with the lowest individual address`,
	)

	// a datapoint without a device: the gateway answers null
	_, body = get(t, h, "/viewer/datapoints/"+ids[6])
	assertContains(t, body, `Assignment not available`)

	_, body = get(t, h, "/viewer/fragments/datapoints/"+ids[2])
	assertContains(t, body, `<a href="/viewer/devices/`+dimmerID+`">Dimmaktor 1</a>`)
}

func TestSemanticContextOfAnOldGatewayAndAFailure(t *testing.T) {
	gw := gatewaytest.New(t)
	ids := gw.DatapointIDs()
	_, body := get(t, dpHandler(t, gw, ""), "/datapoints/"+ids[2])
	if n := strings.Count(body, `Assignment not available`); n != 2 {
		t.Errorf("assignment notes = %d, want 2", n)
	}

	gw = gatewaytest.New(t, gatewaytest.WithRelations())
	ids = gw.DatapointIDs()
	gw.Always("GET /api/v2/datapoints/"+ids[2]+"/device", gatewaytest.Respond(503))
	resp, body := get(t, dpHandler(t, gw, ""), "/datapoints/"+ids[2])
	if resp.StatusCode != 200 {
		t.Errorf("status = %s", resp.Status)
	}
	assertContains(t, body, `The device could not be read.`, `Licht Wohnen`)
}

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

func TestStructurePagesShowWhatWasRead(t *testing.T) {
	h := dpHandler(t, gatewaytest.New(t), "")
	tests := []struct {
		path, title, count, fragment string
	}{
		{"/devices", "Devices", "6 devices read from the gateway.", "/fragments/devices"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			resp, body := get(t, h, tt.path)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status %d", resp.StatusCode)
			}
			assertContains(t, body, `<h1>`+tt.title+`</h1>`, tt.count, `data-refresh-url="`+tt.fragment+`"`)
			_, fragment := get(t, h, tt.fragment)
			assertContains(t, fragment, tt.count)
			if fragment == body {
				t.Error("the fragment is the whole page")
			}
		})
	}
}

func TestStructurePageFailureAndRetry(t *testing.T) {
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
	assertContains(t, again, "6 devices read from the gateway.")
	if strings.Contains(again, "Not available") {
		t.Error("the retry still fails")
	}
}

func TestStructurePagesWithoutGateway(t *testing.T) {
	h := newTestHandler(t, "", time.UTC)
	for _, path := range []string{"/devices", "/locations", "/functions"} {
		resp, body := get(t, h, path)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", path, resp.StatusCode)
		}
		assertContains(t, body, `Not available`)
	}
}

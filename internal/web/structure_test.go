// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"testing"
	"time"
)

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

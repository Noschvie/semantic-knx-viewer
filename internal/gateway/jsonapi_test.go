// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

func TestGetJSON(t *testing.T) {
	h := newHarness(t)
	var out struct {
		Status string `json:"status"`
		Checks []any  `json:"checks"`
	}
	if err := h.client.GetJSON(context.Background(), "/health", nil, &out); err != nil {
		t.Fatal(err)
	}
	if out.Status == "" || len(out.Checks) == 0 {
		t.Errorf("health = %+v, want status and checks", out)
	}
}

func TestGetCollection(t *testing.T) {
	h := newHarness(t)
	col, err := h.client.GetCollection(context.Background(), "/datapoints", nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := h.gw.DatapointIDs()
	if len(col.Data) != len(ids) || col.Page == nil || col.Page.Total != len(ids) || col.Page.Number != 0 {
		t.Fatalf("collection = %d items, page %+v, want %d items on page 0", len(col.Data), col.Page, len(ids))
	}
	if col.HasNext() {
		t.Error("HasNext() = true for a single page")
	}

	var attrs struct {
		Title string `json:"title"`
	}
	first := col.Data[0]
	if first.ID != ids[0] || first.Type != "datapoint" {
		t.Errorf("first resource = %s %s, want datapoint %s", first.Type, first.ID, ids[0])
	}
	if err := first.DecodeAttributes(&attrs); err != nil || attrs.Title == "" {
		t.Errorf("DecodeAttributes() = %q, %v, want a title", attrs.Title, err)
	}
	var meta struct {
		DatapointID string `json:"datapointId"`
	}
	if err := first.DecodeMeta(&meta); err != nil || meta.DatapointID == "" {
		t.Errorf("DecodeMeta() = %q, %v, want a datapoint id", meta.DatapointID, err)
	}
}

func TestGetResource(t *testing.T) {
	h := newHarness(t)
	id := h.gw.DatapointIDs()[0]
	doc, err := h.client.GetResource(context.Background(), Path("datapoints", id), nil)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Data.ID != id {
		t.Errorf("id = %q, want %q", doc.Data.ID, id)
	}

	_, err = h.client.GetResource(context.Background(), Path("datapoints", "no-such-id"), nil)
	wantKind(t, err, KindNotFound)
}

func TestEmptyMembersDecodeToNothing(t *testing.T) {
	var r Resource
	var v struct{ A int }
	if err := r.DecodeAttributes(&v); err != nil {
		t.Errorf("DecodeAttributes() on a resource without attributes = %v, want nil", err)
	}
	if err := r.DecodeMeta(&v); err != nil {
		t.Errorf("DecodeMeta() on a resource without meta = %v, want nil", err)
	}
}

func TestCollectionAndResourceShapesAreChecked(t *testing.T) {
	tests := []struct {
		name  string
		route string
		call  func(*Client) error
		body  string
	}{
		{"collection with a member without an id", datapoint, func(c *Client) error { _, err := c.GetCollection(context.Background(), "/datapoints", nil); return err }, `{"data":[{"type":"datapoints"}]}`},
		{"collection with null data", datapoint, func(c *Client) error { _, err := c.GetCollection(context.Background(), "/datapoints", nil); return err }, `{"data":null}`},
		{"collection without data", datapoint, func(c *Client) error { _, err := c.GetCollection(context.Background(), "/datapoints", nil); return err }, `{"meta":{}}`},
		{"collection with an object", datapoint, func(c *Client) error { _, err := c.GetCollection(context.Background(), "/datapoints", nil); return err }, `{"data":{"id":"1"}}`},
		{"collection with broken meta", datapoint, func(c *Client) error { _, err := c.GetCollection(context.Background(), "/datapoints", nil); return err }, `{"data":[],"meta":{"collection":"x"}}`},
		{"resource with an array", datapoint + "/x", func(c *Client) error { _, err := c.GetResource(context.Background(), "/datapoints/x", nil); return err }, `{"data":[]}`},
		{"resource with null", datapoint + "/x", func(c *Client) error { _, err := c.GetResource(context.Background(), "/datapoints/x", nil); return err }, `{"data":null}`},
		{"resource without an id", datapoint + "/x", func(c *Client) error { _, err := c.GetResource(context.Background(), "/datapoints/x", nil); return err }, `{"data":{"type":"datapoints"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			// Per route, so the token request is still answered normally.
			h.gw.Always(tt.route, gatewaytest.Raw(200, "application/vnd.api+json", tt.body))
			wantKind(t, tt.call(h.client), KindInvalid)
			if got := h.gw.Count(tt.route); got != 1 {
				t.Errorf("%s requests = %d, want 1: the shape check never ran", tt.route, got)
			}
		})
	}
}

func TestHasNext(t *testing.T) {
	tests := []struct {
		page CollectionMeta
		want bool
	}{
		{CollectionMeta{Number: 0, Size: 100, Total: 100}, false},
		{CollectionMeta{Number: 0, Size: 100, Total: 101}, true},
		{CollectionMeta{Number: 1, Size: 100, Total: 101}, false},
		{CollectionMeta{Number: 0, Size: 0, Total: 10}, false},
		{CollectionMeta{Number: 0, Size: 10, Total: 0}, false},
	}
	for _, tt := range tests {
		col := &Collection{Page: &tt.page}
		if got := col.HasNext(); got != tt.want {
			t.Errorf("HasNext() for %+v = %v, want %v", tt.page, got, tt.want)
		}
	}
	if (&Collection{}).HasNext() {
		t.Error("HasNext() = true without meta.collection")
	}
}

func TestQueryIsSent(t *testing.T) {
	h := newHarness(t)
	q := url.Values{"page[size]": {"2"}, "page[number]": {"1"}}
	col, err := h.client.GetCollection(context.Background(), "/datapoints", q)
	if err != nil {
		t.Fatal(err)
	}
	if len(col.Data) != 2 || col.Page.Number != 1 || col.Page.Size != 2 {
		t.Errorf("page = %d items, %+v, want 2 items on page 1 of size 2", len(col.Data), col.Page)
	}
}

func TestEachPageReadsEverything(t *testing.T) {
	h := newHarnessFor(t, gatewaytest.New(t, gatewaytest.WithDatapoints(2500)))
	seen := map[string]bool{}
	pages := 0
	err := h.client.EachPage(context.Background(), "/datapoints", nil, 1000, func(col *Collection) error {
		pages++
		for _, r := range col.Data {
			if seen[r.ID] {
				t.Errorf("datapoint %s delivered twice", r.ID)
			}
			seen[r.ID] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if pages != 3 || len(seen) != 2500 {
		t.Errorf("%d pages with %d datapoints, want 3 pages with 2500", pages, len(seen))
	}
	for _, id := range h.gw.DatapointIDs() {
		if !seen[id] {
			t.Fatalf("datapoint %s missing", id)
		}
	}
}

func TestEachPageClampsThePageSize(t *testing.T) {
	h := newHarness(t)
	for _, size := range []int{-5, 0, 5000} {
		if err := h.client.EachPage(context.Background(), "/datapoints", nil, size, func(*Collection) error { return errStop }); !errors.Is(err, errStop) {
			t.Fatal(err)
		}
	}
	var sizes []string
	for _, r := range h.gw.Requests() {
		if r.Route() == datapoint {
			sizes = append(sizes, r.Query.Get("page[size]"))
		}
	}
	if len(sizes) != 3 || sizes[0] != "1" || sizes[1] != "1" || sizes[2] != "1000" {
		t.Errorf("page sizes = %v, want [1 1 1000]", sizes)
	}
}

var errStop = errors.New("stop")

func TestEachPageNeverLooksCompleteAfterAFailure(t *testing.T) {
	h := newHarnessFor(t, gatewaytest.New(t, gatewaytest.WithDatapoints(2500)))
	// Page 0 works; every later request fails.
	var delivered int
	err := h.client.EachPage(context.Background(), "/datapoints", nil, 1000, func(col *Collection) error {
		delivered += len(col.Data)
		if delivered == 1000 {
			h.gw.Always(datapoint, gatewaytest.Respond(http.StatusServiceUnavailable))
		}
		return nil
	})
	wantKind(t, err, KindServer)
	if delivered != 1000 {
		t.Errorf("delivered %d datapoints, want only the first page", delivered)
	}
}

func TestEachPageStopsWhenTheCallbackFails(t *testing.T) {
	h := newHarnessFor(t, gatewaytest.New(t, gatewaytest.WithDatapoints(2500)))
	pages := 0
	err := h.client.EachPage(context.Background(), "/datapoints", nil, 1000, func(*Collection) error {
		pages++
		return errStop
	})
	if !errors.Is(err, errStop) || pages != 1 {
		t.Errorf("err = %v after %d pages, want errStop after 1", err, pages)
	}
}

func TestEachPageRejectsInconsistentPages(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"no meta.collection", `{"data":[{"id":"1","type":"datapoints"}]}`},
		{"empty page with more to come", `{"data":[],"meta":{"collection":{"number":0,"size":10,"total":50}}}`},
		{"no page size", `{"data":[{"id":"1","type":"datapoints"}],"meta":{"collection":{"number":0,"total":50}}}`},
		{"another page than requested", `{"data":[{"id":"1","type":"datapoints"}],"meta":{"collection":{"number":3,"size":10,"total":50}}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.gw.Always(datapoint, gatewaytest.Raw(200, "application/vnd.api+json", tt.body))
			err := h.client.EachPage(context.Background(), "/datapoints", nil, 10, func(*Collection) error { return nil })
			gwErr := wantKind(t, err, KindInvalid)
			if gwErr.Status != http.StatusOK || gwErr.Attempts != 1 {
				t.Errorf("status %d, attempts %d, want 200 and 1 from the answer", gwErr.Status, gwErr.Attempts)
			}
			if got := h.gw.Count(datapoint); got > 1 {
				t.Errorf("datapoint requests = %d, want the scan to stop at once", got)
			}
		})
	}
}

func TestEachPageIsBounded(t *testing.T) {
	// More pages than a scan may read, each one consistent on its own.
	h := newHarnessFor(t, gatewaytest.New(t, gatewaytest.WithDatapoints(maxPages+5)))
	err := h.client.EachPage(context.Background(), "/datapoints", nil, 1, func(*Collection) error { return nil })
	wantKind(t, err, KindInvalid)
	if got := h.gw.Count(datapoint); got != maxPages {
		t.Errorf("datapoint requests = %d, want %d", got, maxPages)
	}
}

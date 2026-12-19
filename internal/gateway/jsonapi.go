// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/url"
	"strconv"
)

// Resource is a JSON:API resource object. The members stay raw so each caller
// decodes them into the type it needs; values are frequently strings even for
// numbers and booleans (spec 4.1), which only the caller can interpret.
type Resource struct {
	ID            string          `json:"id"`
	Type          string          `json:"type"`
	Attributes    json.RawMessage `json:"attributes,omitempty"`
	Relationships json.RawMessage `json:"relationships,omitempty"`
	Meta          json.RawMessage `json:"meta,omitempty"`
	Links         json.RawMessage `json:"links,omitempty"`
}

// DecodeAttributes decodes the resource's attributes into v; a resource
// without attributes leaves v unchanged.
func (r Resource) DecodeAttributes(v any) error { return decodeMember(r.Attributes, v) }

// DecodeMeta decodes the resource's meta into v; a resource without meta
// leaves v unchanged.
func (r Resource) DecodeMeta(v any) error { return decodeMember(r.Meta, v) }

func decodeMember(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return &Error{Kind: KindInvalid, cause: err}
	}
	return nil
}

// CollectionMeta is meta.collection of a paged collection (spec 4.1):
// Number is zero-based, Total counts all resources of the filtered collection.
type CollectionMeta struct {
	Number int `json:"number"`
	Size   int `json:"size"`
	Total  int `json:"total"`
}

// Collection is a JSON:API collection document.
type Collection struct {
	Data []Resource
	// Page is meta.collection; nil when the answer carries none.
	Page *CollectionMeta
	// Meta is the complete top-level meta, e.g. meta.page and meta.query of
	// history-events.
	Meta json.RawMessage
}

// HasNext reports whether pages follow this one.
func (c *Collection) HasNext() bool {
	return c.Page != nil && c.Page.Size > 0 && (c.Page.Number+1)*c.Page.Size < c.Page.Total
}

// DecodeMeta decodes the top-level meta into v.
func (c *Collection) DecodeMeta(v any) error { return decodeMember(c.Meta, v) }

// Document is a JSON:API document with a single resource.
type Document struct {
	Data Resource
	Meta json.RawMessage
}

// GetJSON reads a plain JSON answer, as the vendor extensions (health, stats)
// deliver, into out. path comes from Path and is relative to APIPath.
func (c *Client) GetJSON(ctx context.Context, path string, query url.Values, out any) error {
	resp, err := c.get(ctx, path, query)
	if err != nil {
		return err
	}
	return decodeBody(resp, out)
}

// GetCollection reads a JSON:API collection.
func (c *Client) GetCollection(ctx context.Context, path string, query url.Values) (*Collection, error) {
	col, _, err := c.getCollection(ctx, path, query)
	return col, err
}

// getCollection is GetCollection that also returns the answer, so callers
// can report its status and attempts with their own checks.
func (c *Client) getCollection(ctx context.Context, path string, query url.Values) (*Collection, *response, error) {
	resp, err := c.get(ctx, path, query)
	if err != nil {
		return nil, nil, err
	}
	var doc struct {
		Data json.RawMessage `json:"data"`
		Meta json.RawMessage `json:"meta"`
	}
	if err := decodeBody(resp, &doc); err != nil {
		return nil, nil, err
	}
	// null or a missing data member would read as an empty collection, and an
	// empty collection means "no datapoints" to the pages.
	if !bytes.HasPrefix(bytes.TrimSpace(doc.Data), []byte("[")) {
		return nil, nil, invalid(resp, "collection without a data array")
	}
	col := &Collection{Meta: doc.Meta}
	if err := json.Unmarshal(doc.Data, &col.Data); err != nil {
		return nil, nil, invalid(resp, err.Error())
	}
	for i, resource := range col.Data {
		if resource.ID == "" {
			return nil, nil, invalid(resp, fmt.Sprintf("collection member %d without an id", i))
		}
	}
	if len(doc.Meta) > 0 {
		var meta struct {
			Collection *CollectionMeta `json:"collection"`
		}
		if err := json.Unmarshal(doc.Meta, &meta); err != nil {
			return nil, nil, invalid(resp, err.Error())
		}
		col.Page = meta.Collection
	}
	return col, resp, nil
}

// GetResource reads a JSON:API document with one resource.
func (c *Client) GetResource(ctx context.Context, path string, query url.Values) (*Document, error) {
	resp, err := c.get(ctx, path, query)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Data json.RawMessage `json:"data"`
		Meta json.RawMessage `json:"meta"`
	}
	if err := decodeBody(resp, &doc); err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(bytes.TrimSpace(doc.Data), []byte("{")) {
		return nil, invalid(resp, "document without a data object")
	}
	out := &Document{Meta: doc.Meta}
	if err := json.Unmarshal(doc.Data, &out.Data); err != nil {
		return nil, invalid(resp, err.Error())
	}
	if out.Data.ID == "" {
		return nil, invalid(resp, "resource without an id")
	}
	return out, nil
}

// Largest page the gateway accepts (spec 4.1), and a bound for runaway scans.
const (
	MaxPageSize = 1000
	maxPages    = 1000
)

// EachPage reads a collection page by page, 0-based, and calls fn for each.
// It stops at the first error, so a scan that failed part way never looks
// complete to the caller: only a nil return means every page was read.
func (c *Client) EachPage(ctx context.Context, path string, query url.Values, pageSize int, fn func(*Collection) error) error {
	pageSize = min(max(pageSize, 1), MaxPageSize)
	for number := 0; ; number++ {
		if number >= maxPages {
			return &Error{Kind: KindInvalid, cause: fmt.Errorf("more than %d pages", maxPages)}
		}
		q := url.Values{}
		for key, values := range query {
			q[key] = values
		}
		q.Set("page[number]", strconv.Itoa(number))
		q.Set("page[size]", strconv.Itoa(pageSize))

		page, resp, err := c.getCollection(ctx, path, q)
		if err != nil {
			return err
		}
		// Without a page size or for another page than requested, HasNext
		// cannot be trusted: a scan would stop early and look complete.
		switch {
		case page.Page == nil:
			return invalid(resp, fmt.Sprintf("page %d without meta.collection", number))
		case page.Page.Size <= 0:
			return invalid(resp, fmt.Sprintf("page %d without a page size", number))
		case page.Page.Number != number:
			return invalid(resp, fmt.Sprintf("asked for page %d, got page %d", number, page.Page.Number))
		}
		if err := fn(page); err != nil {
			return err
		}
		if !page.HasNext() {
			return nil
		}
		// A page that claims more to come but is empty would loop forever.
		if len(page.Data) == 0 {
			return invalid(resp, fmt.Sprintf("page %d is empty but total is %d", number, page.Page.Total))
		}
	}
}

func decodeBody(resp *response, out any) error {
	mediaType, _, _ := mime.ParseMediaType(resp.header.Get("Content-Type"))
	if !isJSON(mediaType) {
		return invalid(resp, "content type "+mediaType)
	}
	if err := json.Unmarshal(resp.body, out); err != nil {
		return invalid(resp, err.Error())
	}
	return nil
}

func invalid(resp *response, why string) *Error {
	return &Error{Kind: KindInvalid, Status: resp.status, Attempts: resp.attempts, cause: fmt.Errorf("%s", why)}
}

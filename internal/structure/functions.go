// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

const (
	// PageSize is the number of entries per page of a list; paging takes
	// place after the search.
	PageSize = 50

	// maxIDLength bounds the ID of a detail request.
	maxIDLength = 200
	// maxQueryRunes bounds a search term.
	maxQueryRunes = 100
)

// Page is one page of the search result.
type Page struct {
	Items []Entry
	// Number is the page shown, from 1; a request beyond the last page is
	// moved to the last one.
	Number int
	// Pages is the number of pages, at least 1.
	Pages int
	// Matches is the number of entries that match.
	Matches int
	// First and Last are the 1-based positions of Items among the matches;
	// both 0 without matches.
	First, Last int
}

// NormalizeQuery trims a search term and bounds its length.
func NormalizeQuery(query string) string {
	query = strings.TrimSpace(query)
	if runes := []rune(query); len(runes) > maxQueryRunes {
		query = strings.TrimSpace(string(runes[:maxQueryRunes]))
	}
	return query
}

// Search returns one page of the entries that contain query in their name,
// internal ID or resource ID, or in the individual address, manufacturer,
// order number or serial number of a device, case-insensitively. An empty
// query matches all. page counts from 1.
func Search(items []Entry, query string, page int) Page {
	query = NormalizeQuery(query)
	matches := items
	if query != "" {
		q := strings.ToLower(query)
		matches = make([]Entry, 0, len(items)/4)
		for _, e := range items {
			if strings.Contains(e.nameLower, q) || strings.Contains(e.internalLower, q) || strings.Contains(e.idLower, q) || slices.ContainsFunc(e.extraLower, func(s string) bool { return strings.Contains(s, q) }) {
				matches = append(matches, e)
			}
		}
	}

	pages := max((len(matches)+PageSize-1)/PageSize, 1)
	page = min(max(page, 1), pages)
	out := Page{Number: page, Pages: pages, Matches: len(matches)}
	if len(matches) > 0 {
		from := (page - 1) * PageSize
		to := min(from+PageSize, len(matches))
		out.Items = matches[from:to]
		out.First, out.Last = from+1, to
	}
	return out
}

// FunctionDatapoint is a datapoint as the list of a function names it. The
// gateway delivers the resource ID and, as title, only the group address.
type FunctionDatapoint struct {
	ID    string
	Title string
}

// Function reads one function by its public resource ID. It is not cached:
// the detail page asks for what is there now. An unknown ID is a
// gateway.KindNotFound error.
func (s *Service) Function(ctx context.Context, id string) (Entry, error) {
	if s.src == nil {
		return Entry{}, ErrNotConfigured
	}
	if id == "" || len(id) > maxIDLength {
		return Entry{}, &gateway.Error{Kind: gateway.KindNotFound}
	}
	doc, err := s.src.GetResource(ctx, gateway.Path("functions", id), nil)
	if err != nil {
		return Entry{}, err
	}
	return decodeEntry(doc.Data), nil
}

// FunctionDatapoints reads all datapoints of a function, in the order of the
// gateway and without duplicates. It is not cached.
func (s *Service) FunctionDatapoints(ctx context.Context, id string) ([]FunctionDatapoint, error) {
	if s.src == nil {
		return nil, ErrNotConfigured
	}
	if id == "" || len(id) > maxIDLength {
		return nil, &gateway.Error{Kind: gateway.KindNotFound}
	}
	var out []FunctionDatapoint
	seen := map[string]bool{}
	err := s.src.EachPage(ctx, gateway.Path("functions", id, "datapoints"), nil, gateway.MaxPageSize, func(col *gateway.Collection) error {
		for _, r := range col.Data {
			if seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			out = append(out, FunctionDatapoint{ID: r.ID, Title: clean(attributeTitle(r.Attributes), maxTextRunes)})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// attributeTitle reads the title of a related resource: the gateway delivers
// the attributes of a function's datapoint as a plain string (the group
// address), the standard has an object with a title.
func attributeTitle(raw json.RawMessage) string {
	if s := str(raw); s != "" {
		return s
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}
	return str(obj["title"])
}

// FunctionLocation reads the location of a function. nil without an error
// means the assignment is not available: the gateway answers with a null
// resource, or with 404 when it does not know the route.
func (s *Service) FunctionLocation(ctx context.Context, id string) (*Entry, error) {
	if s.src == nil {
		return nil, ErrNotConfigured
	}
	if id == "" || len(id) > maxIDLength {
		return nil, &gateway.Error{Kind: gateway.KindNotFound}
	}
	var doc struct {
		Data json.RawMessage `json:"data"`
	}
	if err := s.src.GetJSON(ctx, gateway.Path("functions", id, "location"), nil, &doc); err != nil {
		if gateway.KindOf(err) == gateway.KindNotFound {
			return nil, nil
		}
		return nil, err
	}
	var r gateway.Resource
	if len(doc.Data) == 0 || json.Unmarshal(doc.Data, &r) != nil || r.ID == "" {
		return nil, nil
	}
	e := decodeEntry(r)
	return &e, nil
}

// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

// checkID rejects an ID that cannot belong to a resource, without a request.
func (s *Service) checkID(id string) error {
	if s.src == nil {
		return ErrNotConfigured
	}
	if id == "" || len(id) > maxIDLength {
		return &gateway.Error{Kind: gateway.KindNotFound}
	}
	return nil
}

// Location reads one location by its public resource ID. It is not cached:
// the detail page asks for what is there now. An unknown ID is a
// gateway.KindNotFound error.
func (s *Service) Location(ctx context.Context, id string) (Entry, error) {
	if err := s.checkID(id); err != nil {
		return Entry{}, err
	}
	doc, err := s.src.GetResource(ctx, gateway.Path("locations", id), nil)
	if err != nil {
		return Entry{}, err
	}
	return decodeEntry(doc.Data), nil
}

// ChildLocations reads the direct children of a location, sorted by name and
// without duplicates. It is not cached.
func (s *Service) ChildLocations(ctx context.Context, id string) ([]Entry, error) {
	if err := s.checkID(id); err != nil {
		return nil, err
	}
	children, err := readChildren(ctx, s.src, id)
	sort.SliceStable(children, func(i, j int) bool { return lessEntry(children[i], children[j]) })
	return children, err
}

func readChildren(ctx context.Context, src Source, id string) ([]Entry, error) {
	var out []Entry
	seen := map[string]bool{}
	err := src.EachPage(ctx, gateway.Path("locations", id, "childlocations"), nil, gateway.MaxPageSize, func(col *gateway.Collection) error {
		for _, r := range col.Data {
			if r.ID == "" || seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			out = append(out, decodeEntry(r))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// readParent reads the parent of a location. nil without an error means the
// gateway answered with a null resource: the location has no parent. A 404 is
// an error here, not "no parent": the route may simply not exist.
func readParent(ctx context.Context, src Source, id string) (*Entry, error) {
	var doc struct {
		Data json.RawMessage `json:"data"`
	}
	if err := src.GetJSON(ctx, gateway.Path("locations", id, "parentlocation"), nil, &doc); err != nil {
		return nil, err
	}
	if len(doc.Data) == 0 || string(doc.Data) == "null" {
		return nil, nil
	}
	var r gateway.Resource
	if json.Unmarshal(doc.Data, &r) != nil || r.ID == "" {
		return nil, &gateway.Error{Kind: gateway.KindInvalid}
	}
	e := decodeEntry(r)
	return &e, nil
}

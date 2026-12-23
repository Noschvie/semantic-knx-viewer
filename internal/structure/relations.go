// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

// ErrNotAvailable is the failure of a relation the gateway does not know: it
// answers 404 for the route (a gateway before the relation routes of #120).
// It is no failure of the page, the assignment is simply not available.
var ErrNotAvailable = errors.New("structure: the assignment is not available")

// DatapointRef is a datapoint as the list of a function or a device names it.
type DatapointRef struct {
	ID string
	// Name is empty for the datapoints of a function: there the gateway
	// delivers only the group address, as title.
	Name string
	GA   string
}

// decodeRef reads a datapoint of a relation. A device lists complete
// datapoints with the name as title and the group address in the meta.
func decodeRef(r gateway.Resource) DatapointRef {
	title := clean(attributeTitle(r.Attributes), maxTextRunes)
	var meta map[string]json.RawMessage
	_ = json.Unmarshal(r.Meta, &meta)
	if ga := clean(str(meta["ga"]), maxTextRunes); ga != "" {
		return DatapointRef{ID: r.ID, Name: title, GA: ga}
	}
	return DatapointRef{ID: r.ID, GA: title}
}

// readOne reads the resource on the other end of a single-valued relation
// such as /devices/{id}/location. nil without an error means the assignment
// is not available: the gateway answers with a null resource, or with 404
// when it does not know the route.
func (s *Service) readOne(ctx context.Context, kind, id, relation string, decode func(gateway.Resource) Entry) (*Entry, error) {
	if err := s.checkID(id); err != nil {
		return nil, err
	}
	var doc struct {
		Data json.RawMessage `json:"data"`
	}
	if err := s.src.GetJSON(ctx, gateway.Path(kind, id, relation), nil, &doc); err != nil {
		if gateway.KindOf(err) == gateway.KindNotFound {
			return nil, nil
		}
		return nil, err
	}
	var r gateway.Resource
	if len(doc.Data) == 0 || json.Unmarshal(doc.Data, &r) != nil || r.ID == "" {
		return nil, nil
	}
	e := decode(r)
	return &e, nil
}

// readMany reads all resources of a collection relation, without duplicates.
// With a limit above 0 only that many are read; the rest is not requested.
// A gateway that does not know the route gives ErrNotAvailable.
func (s *Service) readMany(ctx context.Context, kind, id, relation string, decode func(gateway.Resource) Entry, limit int) ([]Entry, error) {
	if err := s.checkID(id); err != nil {
		return nil, err
	}
	var out []Entry
	seen := map[string]bool{}
	errEnough := errors.New("enough")
	size := gateway.MaxPageSize
	if limit > 0 {
		size = limit
	}
	err := s.src.EachPage(ctx, gateway.Path(kind, id, relation), nil, size, func(col *gateway.Collection) error {
		for _, r := range col.Data {
			if r.ID == "" || seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			out = append(out, decode(r))
		}
		if limit > 0 {
			return errEnough
		}
		return nil
	})
	switch {
	case errors.Is(err, errEnough):
		return out, nil
	case gateway.KindOf(err) == gateway.KindNotFound:
		return nil, ErrNotAvailable
	case err != nil:
		return nil, err
	}
	return out, nil
}

// readRefs reads the datapoints of a device or a function in the order of
// the gateway, without duplicates.
func (s *Service) readRefs(ctx context.Context, kind, id, relation string) ([]DatapointRef, error) {
	if err := s.checkID(id); err != nil {
		return nil, err
	}
	var out []DatapointRef
	seen := map[string]bool{}
	err := s.src.EachPage(ctx, gateway.Path(kind, id, relation), nil, gateway.MaxPageSize, func(col *gateway.Collection) error {
		for _, r := range col.Data {
			if r.ID == "" || seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			out = append(out, decodeRef(r))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// FunctionDatapoints reads all datapoints of a function, in the order of the
// gateway and without duplicates. It is not cached.
func (s *Service) FunctionDatapoints(ctx context.Context, id string) ([]DatapointRef, error) {
	return s.readRefs(ctx, "functions", id, "datapoints")
}

// FunctionLocation reads the location of a function. nil without an error
// means the assignment is not available: the gateway answers with a null
// resource, or with 404 when it does not know the route.
func (s *Service) FunctionLocation(ctx context.Context, id string) (*Entry, error) {
	return s.readOne(ctx, "functions", id, "location", decodeEntry)
}

// DeviceLocation reads the location of a device. nil without an error means
// the assignment is not available.
func (s *Service) DeviceLocation(ctx context.Context, id string) (*Entry, error) {
	return s.readOne(ctx, "devices", id, "location", decodeEntry)
}

// DeviceDatapoints reads all datapoints of a device, in the order of the
// gateway. ErrNotAvailable means the gateway does not know the route.
func (s *Service) DeviceDatapoints(ctx context.Context, id string) ([]DatapointRef, error) {
	if err := s.checkID(id); err != nil {
		return nil, err
	}
	refs, err := s.readRefs(ctx, "devices", id, "datapoints")
	if gateway.KindOf(err) == gateway.KindNotFound {
		return nil, ErrNotAvailable
	}
	return refs, err
}

// DatapointDevice reads the primary device of a datapoint: the one with the
// lowest individual address. A datapoint can be connected to more devices.
// nil without an error means the assignment is not available.
func (s *Service) DatapointDevice(ctx context.Context, id string) (*Entry, error) {
	return s.readOne(ctx, "datapoints", id, "device", decodeDevice)
}

// DatapointFunctions reads the functions of a datapoint, sorted by name.
// ErrNotAvailable means the gateway does not know the route.
func (s *Service) DatapointFunctions(ctx context.Context, id string) ([]Entry, error) {
	list, err := s.readMany(ctx, "datapoints", id, "functions", decodeEntry, 0)
	sortEntries(list, lessEntry)
	return list, err
}

// LocationFunctions reads the functions of a location, sorted by name.
// ErrNotAvailable means the gateway does not know the route.
func (s *Service) LocationFunctions(ctx context.Context, id string) ([]Entry, error) {
	list, err := s.readMany(ctx, "locations", id, "functions", decodeEntry, 0)
	sortEntries(list, lessEntry)
	return list, err
}

func sortEntries(list []Entry, less func(a, b Entry) bool) {
	sort.SliceStable(list, func(i, j int) bool { return less(list[i], list[j]) })
}

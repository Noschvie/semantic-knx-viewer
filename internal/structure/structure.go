// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package structure reads the building structure of the gateway: devices,
// locations and functions, each as a cached full scan shared by all
// sessions (spec 3.8 to 3.10, D14). Only the standard KNX IoT routes are
// used (D12).
package structure

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

const (
	maxTextRunes = 200
	// maxNoteRunes bounds a description or a comment.
	maxNoteRunes = 1000
)

// Entry is a device, a location or a function: what every collection has in
// common (the title and the gateway's internal ID) and the members that only
// one of them delivers, which stay empty for the others.
type Entry struct {
	// ID is the public resource ID.
	ID string
	// Title is attributes.title.
	Title string
	// InternalID is meta.internalId.
	InternalID string
	// GroupAddressCount is meta.groupAddressCount of a function, a vendor
	// member; HasCount is false when it was not delivered.
	GroupAddressCount int
	HasCount          bool
	// Kind is what a location is (building, floor or room), from
	// meta.@type without its namespace; empty for any other type.
	Kind string
	// Description and Comment are the optional texts of a location or a device.
	Description, Comment string
	// Device holds the properties of a device; empty for any other resource.
	Device DeviceFields

	nameLower, internalLower, idLower string
	// extraLower are further lower-cased texts the search looks into (the
	// properties of a device); addr is the individual address of a device.
	extraLower []string
	addr       address
	hasAddr    bool
}

// Name is what the pages call the entry: the title, else the internal ID,
// else the resource ID.
func (e Entry) Name() string {
	switch {
	case e.Title != "":
		return e.Title
	case e.InternalID != "":
		return e.InternalID
	}
	return e.ID
}

// decodeEntry tolerates members of an unexpected type by leaving them empty:
// one odd resource must not make the whole set unreadable.
func decodeEntry(r gateway.Resource) Entry {
	var attrs, meta map[string]json.RawMessage
	_ = json.Unmarshal(r.Attributes, &attrs)
	_ = json.Unmarshal(r.Meta, &meta)
	title := str(attrs["title"])
	if title == "" {
		// a related resource may carry its title as the attributes
		title = str(r.Attributes)
	}
	e := Entry{
		ID:          r.ID,
		Title:       clean(title, maxTextRunes),
		InternalID:  clean(str(meta["internalId"]), maxTextRunes),
		Kind:        kindOf(meta["@type"]),
		Description: clean(str(attrs["description"]), maxNoteRunes),
		Comment:     clean(str(attrs["comment"]), maxNoteRunes),
	}
	e.GroupAddressCount, e.HasCount = count(meta["groupAddressCount"])
	e.nameLower = strings.ToLower(e.Name())
	e.internalLower = strings.ToLower(e.InternalID)
	e.idLower = strings.ToLower(e.ID)
	return e
}

// kindOf reads the kind of a location from meta.@type, an array of types such
// as ["knx:room"] (or one string). Only a building, a floor and a room are
// known; the first of these wins.
func kindOf(raw json.RawMessage) string {
	var types []string
	if json.Unmarshal(raw, &types) != nil {
		if one := str(raw); one != "" {
			types = []string{one}
		}
	}
	for _, t := range types {
		if i := strings.LastIndex(t, ":"); i >= 0 {
			t = t[i+1:]
		}
		switch t = strings.ToLower(strings.TrimSpace(t)); t {
		case "building", "floor", "room":
			return t
		}
	}
	return ""
}

// count reads a non-negative number that the gateway may deliver as a number
// or as a string.
func count(raw json.RawMessage) (int, bool) {
	var n int
	if json.Unmarshal(raw, &n) != nil {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return 0, false
		}
		var err error
		if n, err = strconv.Atoi(strings.TrimSpace(s)); err != nil {
			return 0, false
		}
	}
	if n < 0 {
		return 0, false
	}
	return n, true
}

func lessEntry(a, b Entry) bool {
	if a.nameLower != b.nameLower {
		return a.nameLower < b.nameLower
	}
	if a.InternalID != b.InternalID {
		return a.InternalID < b.InternalID
	}
	return a.ID < b.ID
}

func str(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// clean replaces control characters by spaces and cuts the text to limit runes.
func clean(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > limit {
		s = string([]rune(s)[:limit]) + "…"
	}
	return s
}

// Service holds the three sets. A nil source means no gateway is configured.
type Service struct {
	src                           Source
	devices, locations, functions *Set[Entry]
	tree                          *treeCache
	devRel                        *devicesRelation
}

// New creates a Service.
func New(src Source, cfg Config) *Service {
	set := func(name string) *Set[Entry] {
		return newSet(src, cfg, setSpec[Entry]{name: name, path: name, decode: decodeEntry, less: lessEntry})
	}
	s := &Service{src: src, locations: set("locations"), functions: set("functions")}
	s.devices = newSet(src, cfg, setSpec[Entry]{name: "devices", path: "devices", decode: decodeDevice, less: lessDevice})
	s.tree = newTreeCache(src, s.locations)
	s.devRel = &devicesRelation{s: s}
	return s
}

// Devices returns the devices; see Set.Snapshot for force.
func (s *Service) Devices(ctx context.Context, force bool) Snapshot[Entry] {
	return s.devices.Snapshot(ctx, force)
}

// Locations returns the locations.
func (s *Service) Locations(ctx context.Context, force bool) Snapshot[Entry] {
	return s.locations.Snapshot(ctx, force)
}

// Functions returns the functions.
func (s *Service) Functions(ctx context.Context, force bool) Snapshot[Entry] {
	return s.functions.Snapshot(ctx, force)
}

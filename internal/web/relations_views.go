// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"net/url"

	"github.com/a-h/templ"

	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/structure"
)

// What the detail pages show of the relations (spec 3.5, 3.8 to 3.10): the
// related resources as the gateway delivers them. A gateway that does not
// know a relation route answers 404 and the panel says "Assignment not
// available"; nothing is derived from names or group addresses (D12).

// structureURL is the detail page of a device, location or function.
func structureURL(ctx context.Context, a area, id string) templ.SafeURL {
	return appURL(ctx, a.Path+"/"+url.PathEscape(id))
}

// treePath is the path of a location in the tree, root first. Without a path
// it says why: the tree is being read (waiting), or the location is of
// unknown position (unplaced); otherwise the tree does not know it.
func treePath(ts structure.TreeSnapshot, id string) (path []*structure.Node, unplaced, waiting bool) {
	if ts.Tree == nil {
		return nil, false, ts.Building || ts.Locations.Pending || ts.Locations.Scanning
	}
	n := ts.Tree.Find(id)
	if n == nil {
		return nil, false, false
	}
	path = n.Path()
	if path[0].Parent == nil && isUnknown(ts.Tree, path[0]) {
		return nil, true, false
	}
	return path, false, false
}

// RelatedLocation is the location of a device or a function.
type RelatedLocation struct {
	// Entry is nil when the assignment is not available.
	Entry *structure.Entry
	Err   error
	// Path is the hierarchy down to the location, nil when unknown.
	Path []*structure.Node
	// Waiting reports that the tree is being read, so the path follows.
	Waiting bool
}

func newRelatedLocation(e *structure.Entry, err error) RelatedLocation {
	return RelatedLocation{Entry: e, Err: err}
}

// CanRetry reports that reading the location again can help.
func (r RelatedLocation) CanRetry() bool { return failureCanRetry(r.Err) }

// withTree sets the path of the location.
func (r RelatedLocation) withTree(ts structure.TreeSnapshot) RelatedLocation {
	if r.Entry != nil {
		r.Path, _, r.Waiting = treePath(ts, r.Entry.ID)
	}
	return r
}

// RelatedList is the devices or functions on the other end of a relation.
type RelatedList struct {
	Area  area
	Items []structure.Entry
	Err   error
	// Unavailable reports that the gateway does not know the relation, or
	// that an empty list proves nothing (see structure.LocationDevices).
	Unavailable bool
	// Checking reports that the page should ask again soon.
	Checking bool
}

func newRelatedList(a area, items []structure.Entry, err error) RelatedList {
	l := RelatedList{Area: a, Items: items, Err: err}
	if errors.Is(err, structure.ErrNotAvailable) {
		l.Err, l.Unavailable = nil, true
	}
	return l
}

// newDeviceList is the devices of a location: an empty list counts only when
// the gateway is known to deliver the devices of locations.
func newDeviceList(res structure.LocationDevices, err error) RelatedList {
	l := newRelatedList(devicesArea, res.Items, err)
	if l.Err == nil && !l.Unavailable && len(res.Items) == 0 && !res.Reliable {
		l.Unavailable, l.Checking = true, res.Checking
	}
	return l
}

// Problem is what the panel shows when the list could not be read.
func (l RelatedList) Problem(key string) metricState {
	return metricState{Key: key, Message: failureMessage(l.Err), CanRetry: failureCanRetry(l.Err)}
}

// CountText is the line above the list.
func (l RelatedList) CountText() string {
	return plural(len(l.Items), l.Area.Noun[:len(l.Area.Noun)-1]) + "."
}

// EmptyText says that the gateway assigned nothing.
func (l RelatedList) EmptyText() string { return "No " + l.Area.Noun + "." }

// Extra is what follows the name of an entry: the address of a device.
func (l RelatedList) Extra(e structure.Entry) string { return e.Device.Address }

// RelatedOne is a single device on the other end of a relation.
type RelatedOne struct {
	// Entry is nil when the assignment is not available.
	Entry *structure.Entry
	Err   error
}

// CanRetry reports that reading the device again can help.
func (r RelatedOne) CanRetry() bool { return failureCanRetry(r.Err) }

// MemberList is the datapoints of a device or a function: what the gateway
// lists, and the datapoint itself where the datapoint list has it.
type MemberList struct {
	Items []Member
	Err   error
	// Unavailable reports that the gateway does not know the relation.
	Unavailable bool
	// Catalog is the datapoint list the members were looked up in; the
	// members are resolved only when it is complete.
	Catalog datapoints.Snapshot
}

// Member is a datapoint of a device or a function.
type Member struct {
	ID string
	// Name and GA are what the relation itself delivers; the name is empty
	// for the datapoints of a function.
	Name, GA string
	Resolved bool
	DP       datapoints.Datapoint
	Value    datapoints.Display
}

// newMemberList looks the datapoints up in the datapoint list by resource ID.
func newMemberList(list []structure.DatapointRef, err error, catalog datapoints.Snapshot) MemberList {
	m := MemberList{Err: err, Catalog: catalog}
	if errors.Is(err, structure.ErrNotAvailable) {
		m.Err, m.Unavailable = nil, true
	}
	byID := make(map[string]datapoints.Datapoint, len(catalog.Items))
	if m.Ready() {
		for _, dp := range catalog.Items {
			byID[dp.ID] = dp
		}
	}
	for _, ref := range list {
		member := Member{ID: ref.ID, Name: ref.Name, GA: ref.GA}
		if dp, ok := byID[ref.ID]; ok {
			member.Resolved, member.DP, member.Value = true, dp, dp.Display()
		}
		m.Items = append(m.Items, member)
	}
	return m
}

// Ready reports that the datapoint list is complete, so a datapoint that is
// not in it is really missing.
func (m MemberList) Ready() bool { return m.Catalog.Complete }

// Waiting reports that the live part should ask again soon: the datapoint
// list is still being read.
func (m MemberList) Waiting() bool { return m.Catalog.Pending || m.Catalog.Scanning }

// Problem is what the panel shows when the datapoints could not be read.
func (m MemberList) Problem(key string) metricState {
	return metricState{Key: key, Message: failureMessage(m.Err), CanRetry: failureCanRetry(m.Err)}
}

// Text is the line above the datapoints.
func (m MemberList) Text() string {
	return plural(len(m.Items), "datapoint") + " listed by the gateway."
}

// Note says where names and values come from when the list is not there.
func (m MemberList) Note() string {
	if m.Waiting() {
		return "The datapoint list is being read; names and values follow."
	}
	return "The datapoint list is not available, so names and values cannot be shown."
}

// ValueCell is the current value of a member, shortened for the table.
func (m Member) ValueCell() (string, bool) {
	if !m.Value.Present {
		return "", false
	}
	return shorten(m.Value.Text, 80), true
}

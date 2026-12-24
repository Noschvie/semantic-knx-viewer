// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/structure"
)

// maxNodeParam bounds the node parameter, as the structure bounds an ID.
const maxNodeParam = 200

// treeState is what the tree and the detail page share: the search, and the
// location the tree opens at. The breadcrumb of the detail page restores it.
type treeState struct {
	Query string
	Node  string
}

func parseTreeState(values url.Values) treeState {
	s := treeState{Query: structure.NormalizeQuery(values.Get("q")), Node: strings.TrimSpace(values.Get("node"))}
	if utf8.RuneCountInString(s.Node) > maxNodeParam {
		s.Node = ""
	}
	return s
}

func (s treeState) encode(path string, withNode bool) string {
	values := url.Values{}
	if s.Query != "" {
		values.Set("q", s.Query)
	}
	if withNode && s.Node != "" {
		values.Set("node", s.Node)
	}
	if q := values.Encode(); q != "" {
		return path + "?" + q
	}
	return path
}

// kindLabel is the kind of a location for display; empty when the gateway
// names none.
func kindLabel(kind string) string {
	if kind == "" {
		return ""
	}
	return strings.ToUpper(kind[:1]) + kind[1:]
}

// LocationsView is the content of the tree page.
type LocationsView struct {
	StructureView
	Tree     *structure.Tree
	Building bool
	State    treeState
	Search   structure.TreeSearch
	// onPath holds the locations above the node the tree opens at.
	onPath map[string]bool
}

func newLocationsView(ts structure.TreeSnapshot, state treeState, loc *time.Location) LocationsView {
	v := LocationsView{StructureView: newStructureView(locationsArea, ts.Locations, loc), Tree: ts.Tree, Building: ts.Building, State: state}
	if v.Tree != nil {
		v.Search = v.Tree.Search(state.Query)
		if n := v.Tree.Find(state.Node); n != nil && n.Parent != nil {
			v.onPath = map[string]bool{}
			for p := n.Parent; p != nil; p = p.Parent {
				v.onPath[p.ID] = true
			}
		}
	}
	return v
}

// Waiting reports that the live part should ask again soon: the list or the
// tree is being read.
func (v LocationsView) Waiting() bool { return v.StructureView.Waiting() || v.Building }

// Searching reports that the tree is filtered.
func (v LocationsView) Searching() bool { return v.Search.Query != "" }

// Ready reports that there is a tree to show.
func (v LocationsView) Ready() bool { return v.Tree != nil && v.Tree.Count > 0 }

// Progress says what is being read.
func (v LocationsView) Progress() string {
	if len(v.Snap.Items) > 0 || v.Snap.Complete {
		return "Reading the structure of the locations."
	}
	return v.StructureView.Progress()
}

// ProgressBar reports whether the progress has a known maximum.
func (v LocationsView) ProgressBar() bool { return len(v.Snap.Items) == 0 && v.Snap.Expected > 0 }

// FragmentPath is where app.js reloads the live part from.
func (v LocationsView) FragmentPath() string { return v.State.encode("/fragments/locations", true) }

// TreePath is the page with the current search, without a node.
func (v LocationsView) TreePath() string { return v.State.encode("/locations", false) }

// NodeURL is the detail page of a location; it carries the search, so the
// breadcrumb can restore it.
func (v LocationsView) NodeURL(ctx context.Context, id string) templ.SafeURL {
	return appURL(ctx, v.State.encode("/locations/"+url.PathEscape(id), false))
}

// CountText is the number of locations, or of the matches of a search.
func (v LocationsView) CountText() string {
	text := plural(v.Tree.Count, "location")
	if v.Searching() {
		noun := "matches"
		if v.Search.Matches == 1 {
			noun = "match"
		}
		text = fmt.Sprintf("%s %s of %s", number(v.Search.Matches), noun, text)
	}
	if !v.Snap.Complete {
		text += " so far"
	}
	return text
}

// NoMatch reports that a search found nothing.
func (v LocationsView) NoMatch() bool { return v.Searching() && v.Search.Matches == 0 }

// Roots returns the nodes of the top level that stay visible.
func (v LocationsView) Roots(list []*structure.Node) []*structure.Node {
	return v.shown(list, v.Searching())
}

// shown returns the nodes of a list that stay visible: all of them without
// filtering, otherwise the matches and their ancestors.
func (v LocationsView) shown(list []*structure.Node, filtered bool) []*structure.Node {
	if !filtered {
		return list
	}
	var out []*structure.Node
	for _, n := range list {
		if v.Search.Show[n.ID] {
			out = append(out, n)
		}
	}
	return out
}

// Children returns what is listed below a node. In a filtered tree a match
// without matching descendants lists all its children, and the subtree below
// is no longer filtered (the second result).
func (v LocationsView) Children(n *structure.Node, filtered bool) ([]*structure.Node, bool) {
	if !filtered {
		return n.Children, false
	}
	if kids := v.shown(n.Children, true); len(kids) > 0 {
		return kids, true
	}
	if v.Search.Hit[n.ID] {
		return n.Children, false
	}
	return nil, true
}

// Open reports whether a node starts expanded: the top level, the ancestors
// of the node the tree opens at, and what a search found.
func (v LocationsView) Open(n *structure.Node, filtered bool) bool {
	if len(n.Children) == 0 {
		return false
	}
	if v.onPath[n.ID] {
		return true
	}
	if v.Searching() {
		return filtered && (v.Search.Hit[n.ID] || len(v.shown(n.Children, true)) > 0)
	}
	return n.Depth == 0
}

// Focused reports that the tree was opened at this node.
func (v LocationsView) Focused(n *structure.Node) bool { return v.State.Node == n.ID }

// Hit reports that a search matched the node.
func (v LocationsView) Hit(n *structure.Node) bool { return v.Search.Hit[n.ID] }

// UnknownShown lists the locations of unknown position that stay visible.
func (v LocationsView) UnknownShown() []*structure.Node { return v.Roots(v.Tree.Unknown) }

// Expandable reports that some node has children, so Expand all has a use.
func (v LocationsView) Expandable() bool {
	for _, n := range v.Tree.Roots {
		if len(n.Children) > 0 {
			return true
		}
	}
	for _, n := range v.Tree.Unknown {
		if len(n.Children) > 0 {
			return true
		}
	}
	return false
}

// TreeNote tells what is possibly missing from the tree; empty when nothing is.
func (v LocationsView) TreeNote() (title, text string) {
	t := v.Tree
	var parts []string
	if t.FailedChildren > 0 {
		parts = append(parts, fmt.Sprintf("The children of %s could not be read.", plural(t.FailedChildren, "location")))
	}
	if t.FailedParents > 0 {
		parts = append(parts, fmt.Sprintf("The position of %s could not be determined.", plural(t.FailedParents, "location")))
	}
	if t.Mismatch {
		parts = append(parts, "The locations changed while they were read.")
	}
	if len(parts) == 0 {
		return "", ""
	}
	return "The tree is possibly incomplete", strings.Join(parts, " ")
}

// TreeCanRetry reports that reading again can help.
func (v LocationsView) TreeCanRetry() bool { return v.Tree.Retryable() || v.Tree.Mismatch }

// ChildrenText is the number of direct children, or that they are unknown.
func (LocationsView) ChildrenText(n *structure.Node) string {
	switch {
	case n.ChildrenFailed:
		return "Children not available"
	case len(n.Children) == 0:
		return "No children"
	case len(n.Children) == 1:
		return "1 child"
	}
	return fmt.Sprintf("%d children", len(n.Children))
}

// Where tells where a location with a shared name is: the path above it.
func (LocationsView) Where(n *structure.Node) string {
	var names []string
	for _, p := range n.Path() {
		if p != n {
			names = append(names, p.Name())
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "in " + strings.Join(names, " / ")
}

// KindLabel is the kind of a node for display.
func (LocationsView) KindLabel(n *structure.Node) string { return kindLabel(n.Kind) }

// ChildrenID is the DOM ID of the list below a node. IDs that are not safe
// in an attribute selector are hex encoded.
func (LocationsView) ChildrenID(n *structure.Node) string {
	safe := n.ID != ""
	for _, r := range n.ID {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			safe = false
		}
	}
	if safe {
		return "loc-" + n.ID + "-children"
	}
	return "loc-x" + hex.EncodeToString([]byte(n.ID)) + "-children"
}

// Expanded is the value of aria-expanded.
func (LocationsView) Expanded(open bool) string {
	if open {
		return "true"
	}
	return "false"
}

// ToggleLabel is the accessible name of the expand button.
func (v LocationsView) ToggleLabel(n *structure.Node, open bool) string {
	if open {
		return "Collapse " + n.Name()
	}
	return "Expand " + n.Name()
}

// LocationView is the content of the detail page of a location.
type LocationView struct {
	ID  string
	Loc structure.Entry
	// Err is why the location could not be read.
	Err     error
	Fetched time.Time

	Children    []structure.Entry
	ChildrenErr error

	// Devices and Functions are the relations of the location.
	Devices, Functions RelatedList

	// Path is the locations from the root down to this one; nil when the tree
	// is not available or does not know where the location is.
	Path []*structure.Node
	// PathState says why Path is nil.
	TreeWaiting bool
	Unplaced    bool

	State treeState
	Tz    *time.Location
}

func newLocationView(id string, loc structure.Entry, err error, fetched time.Time, state treeState, tz *time.Location) LocationView {
	return LocationView{ID: id, Loc: loc, Err: err, Fetched: fetched, State: state, Tz: tz}
}

// withChildren sets the child locations.
func (v LocationView) withChildren(children []structure.Entry, err error) LocationView {
	v.Children, v.ChildrenErr = children, err
	return v
}

// Waiting reports that the live part should ask again soon: the tree is
// being read or the check of the devices relation is running.
func (v LocationView) Waiting() bool { return v.TreeWaiting || v.Devices.Checking }

// withTree sets the path of the location from the tree.
func (v LocationView) withTree(ts structure.TreeSnapshot) LocationView {
	v.Path, v.Unplaced, v.TreeWaiting = treePath(ts, v.ID)
	return v
}

func isUnknown(t *structure.Tree, n *structure.Node) bool {
	for _, u := range t.Unknown {
		if u == n {
			return true
		}
	}
	return false
}

// NotFound reports that the gateway has no location with this ID.
func (v LocationView) NotFound() bool {
	return v.Err != nil && gateway.KindOf(v.Err) == gateway.KindNotFound
}

// Heading is the page title: the name, so the page says what it is about.
func (v LocationView) Heading() string {
	switch {
	case v.Err == nil:
		return v.Loc.Name()
	case v.NotFound():
		return "Location not found"
	}
	return "Location"
}

// Subtitle is the line below the title.
func (v LocationView) Subtitle() string {
	if v.Err != nil {
		return "Properties and child locations of a location."
	}
	kind := kindLabel(v.Loc.Kind)
	if kind == "" {
		kind = "Location"
	}
	if v.Loc.InternalID != "" && v.Loc.InternalID != v.Loc.Name() {
		return kind + " " + v.Loc.InternalID
	}
	return kind
}

// Crumbs is the trail "Locations / <ancestors> / <name>"; the first entry
// restores the tree at this location.
func (v LocationView) Crumbs() []Crumb {
	last := "Location"
	switch {
	case v.Err == nil:
		last = v.Loc.Name()
	case v.NotFound():
		last = "Not found"
	}
	crumbs := []Crumb{{Label: "Locations", Href: v.ListPath()}}
	for _, n := range v.Path {
		if n.ID != v.ID {
			crumbs = append(crumbs, Crumb{Label: n.Name(), Href: v.State.encode("/locations/"+url.PathEscape(n.ID), false)})
		}
	}
	return append(crumbs, Crumb{Label: last})
}

// ListPath is the tree, opened at this location, with the search the user
// came from.
func (v LocationView) ListPath() string {
	state := v.State
	if v.Err == nil {
		state.Node = v.ID
	} else {
		state.Node = ""
	}
	return state.encode("/locations", true)
}

// FragmentPath is where app.js reloads the live part from.
func (v LocationView) FragmentPath() string {
	return v.State.encode("/fragments/locations/"+url.PathEscape(v.ID), false)
}

// ChildURL is the detail page of a child location or of one on the path.
func (v LocationView) ChildURL(ctx context.Context, id string) templ.SafeURL {
	return appURL(ctx, v.State.encode("/locations/"+url.PathEscape(id), false))
}

// Problem is what the page shows when the location could not be read.
func (v LocationView) Problem() metricState {
	return metricState{Key: "location", Message: failureMessage(v.Err), CanRetry: failureCanRetry(v.Err)}
}

// ChildrenProblem is what the child locations panel shows when they could
// not be read.
func (v LocationView) ChildrenProblem() metricState {
	return metricState{Key: "location", Message: failureMessage(v.ChildrenErr), CanRetry: failureCanRetry(v.ChildrenErr)}
}

// Facts lists the properties as far as the gateway delivered them; missing
// ones are "Not available". Description and comment are shown only when the
// gateway delivered them.
func (v LocationView) Facts() []Fact {
	kind := kindLabel(v.Loc.Kind)
	facts := []Fact{
		{"Name", orMissing(v.Loc.Title)},
		{"Kind", orMissing(kind)},
		{"Internal ID", orMissing(v.Loc.InternalID)},
		{"Resource ID", orMissing(v.Loc.ID)},
	}
	if v.Loc.Description != "" {
		facts = append(facts, Fact{"Description", v.Loc.Description})
	}
	if v.Loc.Comment != "" {
		facts = append(facts, Fact{"Comment", v.Loc.Comment})
	}
	return facts
}

// ChildrenText is the line above the child locations.
func (v LocationView) ChildrenText() string {
	return plural(len(v.Children), "child location") + "."
}

// KindLabel is the kind of a child for display.
func (LocationView) KindLabel(e structure.Entry) string { return kindLabel(e.Kind) }

// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/structure"
)

// FunctionsView is the content of the list of functions.
type FunctionsView struct {
	StructureView
	Page  structure.Page
	State listState
}

func newFunctionsView(snap structure.Snapshot[structure.Entry], state listState, loc *time.Location) FunctionsView {
	v := FunctionsView{StructureView: newStructureView(functionsArea, snap, loc), State: state}
	v.Page = structure.Search(snap.Items, state.Query, state.Page)
	v.State.Page = v.Page.Number
	return v
}

// IncompleteTitle names what is possibly incomplete.
func (v FunctionsView) IncompleteTitle() string {
	if v.State.Query != "" {
		return "Search results possibly incomplete"
	}
	return "The list is possibly incomplete"
}

// IncompleteText says how much was read.
func (v FunctionsView) IncompleteText() string {
	text := v.ErrorMessage() + " "
	if v.Snap.Total > 0 {
		return text + fmt.Sprintf("Only %s of %s functions could be read.", number(len(v.Snap.Items)), number(v.Snap.Total))
	}
	return text + fmt.Sprintf("Only %s could be read.", plural(len(v.Snap.Items), "function"))
}

// CountText is the hit count above the table. It says "so far" for a list
// that is not complete, because only a complete scan makes the count final.
func (v FunctionsView) CountText() string {
	p := v.Page
	noun := "functions"
	if v.State.Query != "" {
		noun = "matches"
	}
	text := fmt.Sprintf("Showing %s–%s of %s %s", number(p.First), number(p.Last), number(p.Matches), noun)
	if !v.Snap.Complete {
		text += " so far"
	}
	return text
}

// ListPath is the list at a page with the current search.
func (v FunctionsView) ListPath(page int) string {
	state := v.State
	state.Page = page
	return state.withQuery("/functions")
}

// FragmentPath is where app.js reloads the live part from.
func (v FunctionsView) FragmentPath() string { return v.State.withQuery("/fragments/functions") }

// RowURL is the detail page of a row; it carries the list state, so the
// breadcrumb can restore it.
func (v FunctionsView) RowURL(ctx context.Context, id string) templ.SafeURL {
	return appURL(ctx, v.State.withQuery("/functions/"+url.PathEscape(id)))
}

// CountCell is the number of datapoints of a row.
func (FunctionsView) CountCell(e structure.Entry) string {
	if !e.HasCount {
		return ""
	}
	return strconv.Itoa(e.GroupAddressCount)
}

// FunctionMember is a datapoint of a function: what the gateway lists, and
// the datapoint itself where the datapoint list has it.
type FunctionMember struct {
	ID string
	// GA is the title the gateway delivers, the group address.
	GA       string
	Resolved bool
	DP       datapoints.Datapoint
	Value    datapoints.Display
}

// FunctionView is the content of the detail page of a function.
type FunctionView struct {
	ID string
	Fn structure.Entry
	// Err is why the function could not be read.
	Err     error
	Fetched time.Time

	Members    []FunctionMember
	MembersErr error
	// Catalog is the datapoint list the members were looked up in; the
	// members are resolved only when it is complete.
	Catalog datapoints.Snapshot

	// Location is nil when the assignment is not available.
	Location    *structure.Entry
	LocationErr error

	State listState
	Loc   *time.Location
}

// newFunctionView joins the function, its datapoints and its location. The
// members are looked up in the datapoint list by resource ID.
func newFunctionView(id string, fn structure.Entry, fnErr error, fetched time.Time, state listState, loc *time.Location) FunctionView {
	return FunctionView{ID: id, Fn: fn, Err: fnErr, Fetched: fetched, State: state, Loc: loc}
}

// withMembers sets the datapoints of the function and resolves them.
func (v FunctionView) withMembers(list []structure.FunctionDatapoint, err error, catalog datapoints.Snapshot) FunctionView {
	v.MembersErr, v.Catalog = err, catalog
	byID := make(map[string]datapoints.Datapoint, len(catalog.Items))
	if v.CatalogReady() {
		for _, dp := range catalog.Items {
			byID[dp.ID] = dp
		}
	}
	for _, m := range list {
		member := FunctionMember{ID: m.ID, GA: m.Title}
		if dp, ok := byID[m.ID]; ok {
			member.Resolved, member.DP, member.Value = true, dp, dp.Display()
		}
		v.Members = append(v.Members, member)
	}
	return v
}

// CatalogReady reports that the datapoint list is complete, so a datapoint
// that is not in it is really missing.
func (v FunctionView) CatalogReady() bool { return v.Catalog.Complete }

// CatalogWaiting reports that the live part should ask again soon: the
// datapoint list is still being read.
func (v FunctionView) CatalogWaiting() bool { return v.Catalog.Pending || v.Catalog.Scanning }

// NotFound reports that the gateway has no function with this ID.
func (v FunctionView) NotFound() bool {
	return v.Err != nil && gateway.KindOf(v.Err) == gateway.KindNotFound
}

// Heading is the page title: the name, so the page says what it is about.
func (v FunctionView) Heading() string {
	switch {
	case v.Err == nil:
		return v.Fn.Name()
	case v.NotFound():
		return "Function not found"
	}
	return "Function"
}

// Subtitle is the line below the title.
func (v FunctionView) Subtitle() string {
	if v.Err == nil && v.Fn.InternalID != "" && v.Fn.InternalID != v.Fn.Name() {
		return "Function " + v.Fn.InternalID
	}
	return "Properties, datapoints and location of a function."
}

// Crumbs is the trail "Functions / <name>"; the first entry restores the
// list's search and page.
func (v FunctionView) Crumbs() []Crumb {
	last := "Function"
	switch {
	case v.Err == nil:
		last = v.Fn.Name()
	case v.NotFound():
		last = "Not found"
	}
	return []Crumb{{Label: "Functions", Href: v.ListPath()}, {Label: last}}
}

// ListPath is the list with the state the user came from.
func (v FunctionView) ListPath() string { return v.State.withQuery("/functions") }

// FragmentPath is where app.js reloads the live part from.
func (v FunctionView) FragmentPath() string {
	return v.State.withQuery("/fragments/functions/" + url.PathEscape(v.ID))
}

// Problem is what the page shows when the function could not be read.
func (v FunctionView) Problem() metricState {
	return metricState{Key: "function", Message: failureMessage(v.Err), CanRetry: failureCanRetry(v.Err)}
}

// MembersProblem is what the datapoints panel shows when they could not be read.
func (v FunctionView) MembersProblem() metricState {
	return metricState{Key: "function", Message: failureMessage(v.MembersErr), CanRetry: failureCanRetry(v.MembersErr)}
}

// Facts lists the properties as far as the gateway delivered them; missing
// ones are "Not available".
func (v FunctionView) Facts() []Fact {
	count := "Not available"
	if v.Fn.HasCount {
		count = number(v.Fn.GroupAddressCount)
	}
	return []Fact{
		{"Name", orMissing(v.Fn.Title)},
		{"Internal ID", orMissing(v.Fn.InternalID)},
		{"Resource ID", orMissing(v.Fn.ID)},
		{"Datapoints", count},
	}
}

// MembersText is the line above the datapoints.
func (v FunctionView) MembersText() string {
	return plural(len(v.Members), "datapoint") + " listed by the gateway."
}

// CatalogNote says where names and values come from.
func (v FunctionView) CatalogNote() string {
	switch {
	case v.CatalogReady() && !v.Catalog.Fetched.IsZero():
		return "Names, types and values come from the datapoint list as of " + clockTime(v.Loc, v.Catalog.Fetched) + "."
	case v.CatalogWaiting():
		return "The datapoint list is being read; names and values follow."
	}
	return "The datapoint list is not available, so names and values cannot be shown."
}

// ValueCell is the current value of a member, shortened for the table.
func (m FunctionMember) ValueCell() (string, bool) {
	if !m.Value.Present {
		return "", false
	}
	return shorten(m.Value.Text, 80), true
}

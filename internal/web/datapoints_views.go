// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/history"
)

// Catalog is the shared datapoint cache behind the list and the detail page;
// *datapoints.Service implements it.
type Catalog interface {
	Snapshot(ctx context.Context, force bool) datapoints.Snapshot
	Get(ctx context.Context, id string) (datapoints.Datapoint, time.Time, error)
}

// failureMessage is the text for a failed read of datapoints; it never holds
// gateway details.
func failureMessage(err error) string {
	if errors.Is(err, datapoints.ErrChanged) {
		return "The datapoints changed while they were read."
	}
	return dashboard.Message(err)
}

func failureCanRetry(err error) bool {
	return errors.Is(err, datapoints.ErrChanged) || dashboard.CanRetry(err)
}

// listState is what the list shares with the detail page: the search and the
// page. The breadcrumb of the detail page restores it.
type listState struct {
	Query string
	Page  int
	// Events is the page of the event table of the detail page; the list
	// and the breadcrumb do not carry it.
	Events int
	// Range, From and To are the history range of the detail page, as they
	// were typed: the name of a preset or "custom", and the local times of a
	// custom range. The list and the breadcrumb do not carry them either.
	Range, From, To string
}

// inputLimit bounds the text of a range input; a time is 19 characters.
const inputLimit = 40

func parseListState(values url.Values) listState {
	s := listState{
		Query:  datapoints.NormalizeQuery(values.Get("q")),
		Page:   positive(values.Get("page")),
		Events: positive(values.Get("hp")),
		Range:  boundedInput(values.Get("range")),
		From:   boundedInput(values.Get("from")),
		To:     boundedInput(values.Get("to")),
	}
	if s.Range == "" && (s.From != "" || s.To != "") {
		s.Range = string(history.Custom)
	}
	if s.Range != string(history.Custom) {
		s.From, s.To = "", ""
	}
	if s.Range == string(history.Last24Hours) {
		s.Range = ""
	}
	return s
}

// boundedInput keeps at most inputLimit characters, never splitting one.
func boundedInput(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > inputLimit {
		return string(r[:inputLimit])
	}
	return s
}

// positive reads a page number; anything else is page 1.
func positive(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 1
	}
	return n
}

// withQuery appends the search and the page to a path as a query string.
func (s listState) withQuery(path string) string { return s.encode(path, 1, false) }

// withEvents is withQuery, the history range and the page of the event table.
func (s listState) withEvents(path string, events int) string { return s.encode(path, events, true) }

// withPreset is withQuery and the range of a preset: the first page of its
// events.
func (s listState) withPreset(path string, preset history.Preset) string {
	s.Range, s.From, s.To = string(preset), "", ""
	if preset == history.Last24Hours {
		s.Range = ""
	}
	return s.encode(path, 1, true)
}

func (s listState) encode(path string, events int, withRange bool) string {
	values := url.Values{}
	if s.Query != "" {
		values.Set("q", s.Query)
	}
	if s.Page > 1 {
		values.Set("page", strconv.Itoa(s.Page))
	}
	if withRange && s.Range != "" {
		values.Set("range", s.Range)
		if s.From != "" {
			values.Set("from", s.From)
		}
		if s.To != "" {
			values.Set("to", s.To)
		}
	}
	if events > 1 {
		values.Set("hp", strconv.Itoa(events))
	}
	if q := values.Encode(); q != "" {
		return path + "?" + q
	}
	return path
}

// DatapointsView is the content of the list page.
type DatapointsView struct {
	Snap  datapoints.Snapshot
	Page  datapoints.Page
	State listState
	Loc   *time.Location
}

func newDatapointsView(snap datapoints.Snapshot, state listState, loc *time.Location) DatapointsView {
	v := DatapointsView{Snap: snap, State: state, Loc: loc}
	v.Page = snap.Search(state.Query, state.Page)
	v.State.Page = v.Page.Number
	return v
}

// Failed reports that there is no list at all because the scan failed.
func (v DatapointsView) Failed() bool {
	return !v.Snap.Pending && len(v.Snap.Items) == 0 && !v.Snap.Complete && v.Snap.Err != nil
}

// Partial reports that only a part of the datapoints was read.
func (v DatapointsView) Partial() bool {
	return !v.Snap.Pending && !v.Snap.Complete && len(v.Snap.Items) > 0
}

// Outdated reports that the list is a complete older one that could not be
// refreshed.
func (v DatapointsView) Outdated() bool { return v.Snap.Complete && v.Snap.Err != nil }

// Waiting reports that the live part should ask again soon: a scan runs.
func (v DatapointsView) Waiting() bool { return v.Snap.Pending || v.Snap.Scanning }

// Problem is what the panel shows when there is no list.
func (v DatapointsView) Problem() metricState {
	return metricState{Key: "datapoints", Message: v.ErrorMessage(), CanRetry: failureCanRetry(v.Snap.Err)}
}

func (v DatapointsView) ErrorMessage() string { return failureMessage(v.Snap.Err) }

// CanRetry reports whether a retry can help after the failure.
func (v DatapointsView) CanRetry() bool { return failureCanRetry(v.Snap.Err) }

// ProgressValue and ProgressMax feed the progress bar; the maximum is 0 until
// the first page told the total.
func (v DatapointsView) ProgressValue() string { return strconv.Itoa(v.Snap.Loaded) }
func (v DatapointsView) ProgressMax() string   { return strconv.Itoa(v.Snap.Expected) }

// Progress says how far the scan is.
func (v DatapointsView) Progress() string {
	if v.Snap.Expected == 0 {
		return "Waiting for the gateway."
	}
	return fmt.Sprintf("Loaded %s of %s datapoints.", number(v.Snap.Loaded), number(v.Snap.Expected))
}

// IncompleteTitle names what is possibly incomplete.
func (v DatapointsView) IncompleteTitle() string {
	if v.State.Query != "" {
		return "Search results possibly incomplete"
	}
	return "The list is possibly incomplete"
}

// IncompleteText says how much was read.
func (v DatapointsView) IncompleteText() string {
	text := v.ErrorMessage() + " "
	if v.Snap.Total > 0 {
		return text + fmt.Sprintf("Only %s of %s datapoints could be read.", number(len(v.Snap.Items)), number(v.Snap.Total))
	}
	return text + fmt.Sprintf("Only %s could be read.", plural(len(v.Snap.Items), "datapoint"))
}

// CountText is the hit count above the table. It says "so far" for a list
// that is not complete, because only a complete scan makes the count final.
func (v DatapointsView) CountText() string {
	p := v.Page
	noun := "datapoints"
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
func (v DatapointsView) ListPath(page int) string {
	state := v.State
	state.Page = page
	return state.withQuery("/datapoints")
}

// FragmentPath is where app.js reloads the live part from.
func (v DatapointsView) FragmentPath() string { return v.State.withQuery("/fragments/datapoints") }

// RowURL is the detail page of a row; it carries the list state, so the
// breadcrumb can restore it.
func (v DatapointsView) RowURL(ctx context.Context, id string) templ.SafeURL {
	return appURL(ctx, v.State.withQuery("/datapoints/"+url.PathEscape(id)))
}

// DatapointView is the content of the detail page.
type DatapointView struct {
	ID      string
	DP      datapoints.Datapoint
	Value   datapoints.Display
	Fetched time.Time
	// Err is why the datapoint could not be read.
	Err   error
	State listState
	Loc   *time.Location
	// History is the history panel of the datapoint, set by the handler.
	History HistoryView
	// Context is the device and the functions of the datapoint.
	Context SemanticContext
}

// SemanticContext is where a datapoint belongs, as the gateway assigns it
// (spec 3.5).
type SemanticContext struct {
	// Device is the primary device: the one with the lowest individual
	// address; the datapoint can be connected to more devices.
	Device    RelatedOne
	Functions RelatedList
}

func newDatapointView(id string, dp datapoints.Datapoint, fetched time.Time, err error, state listState, loc *time.Location) DatapointView {
	v := DatapointView{ID: id, DP: dp, Fetched: fetched, Err: err, State: state, Loc: loc}
	if err == nil {
		v.Value = dp.Display()
	}
	return v
}

// NotFound reports that the gateway has no datapoint with this ID.
func (v DatapointView) NotFound() bool {
	return v.Err != nil && gateway.KindOf(v.Err) == gateway.KindNotFound
}

// Heading is the page title: the name, so the page says what it is about.
func (v DatapointView) Heading() string {
	switch {
	case v.Err == nil:
		return v.DP.Name()
	case v.NotFound():
		return "Datapoint not found"
	}
	return "Datapoint"
}

// Subtitle is the line below the title.
func (v DatapointView) Subtitle() string {
	var parts []string
	if v.Err == nil {
		if v.DP.GA != "" {
			parts = append(parts, "Group address "+v.DP.GA)
		}
		if v.DP.DPT != "" {
			parts = append(parts, "DPT "+v.DP.DPT)
		}
	}
	if len(parts) == 0 {
		return "Current value and properties of a datapoint."
	}
	return strings.Join(parts, " · ")
}

// Crumbs is the trail "Datapoints / <name>"; the first entry restores the
// list's search and page.
func (v DatapointView) Crumbs() []Crumb {
	last := "Datapoint"
	switch {
	case v.Err == nil:
		last = v.DP.Name()
	case v.NotFound():
		last = "Not found"
	}
	return []Crumb{{Label: "Datapoints", Href: v.ListPath()}, {Label: last}}
}

// ListPath is the list with the state the user came from.
func (v DatapointView) ListPath() string { return v.State.withQuery("/datapoints") }

// FragmentPath is where app.js reloads the live part from; the history has
// its own (HistoryView.FragmentPath).
func (v DatapointView) FragmentPath() string {
	return v.State.withQuery("/fragments/datapoints/" + url.PathEscape(v.ID))
}

// Problem is what the page shows when the datapoint could not be read.
func (v DatapointView) Problem() metricState {
	return metricState{Key: "datapoint", Message: failureMessage(v.Err), CanRetry: failureCanRetry(v.Err)}
}

// Facts lists the properties as far as the gateway delivered them; missing
// ones are "Not available".
func (v DatapointView) Facts() []Fact {
	dp := v.DP
	return []Fact{
		{"Resource ID", orMissing(dp.ID)},
		{"Datapoint ID", orMissing(dp.DatapointID)},
		{"Group address", orMissing(dp.GA)},
		{"DPT", orMissing(dp.DPT)},
		{"DPT at capture", orMissing(dp.DPTAtCapture)},
		{"Datapoint type", orMissing(strings.Join(dp.Types, ", "))},
		{"Value type", orMissing(dp.ValueType)},
		{"Readable", yesNo(dp.Readable)},
		{"Writable", yesNo(dp.Writable)},
	}
}

func orMissing(s string) string {
	if s == "" {
		return "Not available"
	}
	return s
}

func yesNo(b *bool) string {
	switch {
	case b == nil:
		return "Not available"
	case *b:
		return "Yes"
	}
	return "No"
}

// dateTimeZone is a time with seconds and the abbreviation of the time zone,
// e.g. "18 Dec 2026, 07:12:44 CET".
func dateTimeZone(loc *time.Location, t time.Time) string {
	return t.In(loc).Format("2 Jan 2006, 15:04:05 MST")
}

// shorten bounds the text of a table cell; the detail page shows the whole
// value.
func shorten(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}

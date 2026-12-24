// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/structure"
)

// DevicesView is the content of the list of devices.
type DevicesView struct {
	StructureView
	Page  structure.Page
	State listState
}

func newDevicesView(snap structure.Snapshot[structure.Entry], state listState, loc *time.Location) DevicesView {
	v := DevicesView{StructureView: newStructureView(devicesArea, snap, loc), State: state}
	v.Page = structure.Search(snap.Items, state.Query, state.Page)
	v.State.Page = v.Page.Number
	return v
}

// IncompleteTitle names what is possibly incomplete.
func (v DevicesView) IncompleteTitle() string {
	if v.State.Query != "" {
		return "Search results possibly incomplete"
	}
	return "The list is possibly incomplete"
}

// IncompleteText says how much was read.
func (v DevicesView) IncompleteText() string {
	text := v.ErrorMessage() + " "
	if v.Snap.Total > 0 {
		return text + fmt.Sprintf("Only %s of %s devices could be read.", number(len(v.Snap.Items)), number(v.Snap.Total))
	}
	return text + fmt.Sprintf("Only %s could be read.", plural(len(v.Snap.Items), "device"))
}

// CountText is the hit count above the table. It says "so far" for a list
// that is not complete, because only a complete scan makes the count final.
func (v DevicesView) CountText() string {
	p := v.Page
	noun := "devices"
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
func (v DevicesView) ListPath(page int) string {
	state := v.State
	state.Page = page
	return state.withQuery("/devices")
}

// FragmentPath is where app.js reloads the live part from.
func (v DevicesView) FragmentPath() string { return v.State.withQuery("/fragments/devices") }

// RowURL is the detail page of a row; it carries the list state, so the
// breadcrumb can restore it.
func (v DevicesView) RowURL(ctx context.Context, id string) templ.SafeURL {
	return appURL(ctx, v.State.withQuery("/devices/"+url.PathEscape(id)))
}

// DeviceView is the content of the detail page of a device.
type DeviceView struct {
	ID  string
	Dev structure.Entry
	// Err is why the device could not be read.
	Err     error
	Fetched time.Time

	State listState
	Loc   *time.Location

	// Place is the location of the device and Members its datapoints.
	Place   RelatedLocation
	Members MemberList
}

func newDeviceView(id string, dev structure.Entry, err error, fetched time.Time, state listState, loc *time.Location) DeviceView {
	return DeviceView{ID: id, Dev: dev, Err: err, Fetched: fetched, State: state, Loc: loc}
}

// Waiting reports that the live part should ask again soon: the datapoint
// list or the tree is being read.
func (v DeviceView) Waiting() bool { return v.Members.Waiting() || v.Place.Waiting }

// NotFound reports that the gateway has no device with this ID.
func (v DeviceView) NotFound() bool {
	return v.Err != nil && gateway.KindOf(v.Err) == gateway.KindNotFound
}

// Heading is the page title: the name, so the page says what it is about.
func (v DeviceView) Heading() string {
	switch {
	case v.Err == nil:
		return v.Dev.Name()
	case v.NotFound():
		return "Device not found"
	}
	return "Device"
}

// Subtitle is the line below the title.
func (v DeviceView) Subtitle() string {
	if v.Err == nil && v.Dev.Device.Address != "" {
		return "Device " + v.Dev.Device.Address
	}
	return "Properties, location and datapoints of a device."
}

// Crumbs is the trail "Devices / <name>"; the first entry restores the
// list's search and page.
func (v DeviceView) Crumbs() []Crumb {
	last := "Device"
	switch {
	case v.Err == nil:
		last = v.Dev.Name()
	case v.NotFound():
		last = "Not found"
	}
	return []Crumb{{Label: "Devices", Href: v.ListPath()}, {Label: last}}
}

// ListPath is the list with the state the user came from.
func (v DeviceView) ListPath() string { return v.State.withQuery("/devices") }

// FragmentPath is where app.js reloads the live part from.
func (v DeviceView) FragmentPath() string {
	return v.State.withQuery("/fragments/devices/" + url.PathEscape(v.ID))
}

// Problem is what the page shows when the device could not be read.
func (v DeviceView) Problem() metricState {
	return metricState{Key: "device", Message: failureMessage(v.Err), CanRetry: failureCanRetry(v.Err)}
}

// Facts lists the properties as far as the gateway delivered them; an empty
// string is a missing item.
func (v DeviceView) Facts() []Fact {
	d := v.Dev.Device
	return []Fact{
		{"Name", orMissing(v.Dev.Title)},
		{"Individual address", orMissing(d.Address)},
		{"Manufacturer", orMissing(d.Manufacturer)},
		{"Order number", orMissing(d.OrderNumber)},
		{"Serial number", orMissing(d.SerialNumber)},
		{"Medium", orMissing(d.MediaType)},
		{"Status", orMissing(d.State)},
		{"Internal ID", orMissing(v.Dev.InternalID)},
		{"Resource ID", orMissing(v.Dev.ID)},
		{"Description", orMissing(v.Dev.Description)},
		{"Comment", orMissing(v.Dev.Comment)},
		{"Last modified", orMissing(v.when(d.LastModified))},
		{"Last downloaded", orMissing(v.when(d.LastDownloaded))},
	}
}

// when shows a time in the viewer's time zone; a text that is no time is
// shown as delivered.
func (v DeviceView) when(s string) string {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return dateTime(v.Loc, t)
	}
	return s
}

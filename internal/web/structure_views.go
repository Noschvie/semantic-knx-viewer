// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/structure"
)

// Structure is the shared cache of devices, locations and functions;
// *structure.Service implements it.
type Structure interface {
	Devices(ctx context.Context, force bool) structure.Snapshot[structure.Entry]
	Device(ctx context.Context, id string) (structure.Entry, error)
	Locations(ctx context.Context, force bool) structure.Snapshot[structure.Entry]
	Functions(ctx context.Context, force bool) structure.Snapshot[structure.Entry]
	Function(ctx context.Context, id string) (structure.Entry, error)
	FunctionDatapoints(ctx context.Context, id string) ([]structure.DatapointRef, error)
	FunctionLocation(ctx context.Context, id string) (*structure.Entry, error)
	DeviceLocation(ctx context.Context, id string) (*structure.Entry, error)
	DeviceDatapoints(ctx context.Context, id string) ([]structure.DatapointRef, error)
	DatapointDevice(ctx context.Context, id string) (*structure.Entry, error)
	DatapointFunctions(ctx context.Context, id string) ([]structure.Entry, error)
	LocationDevices(ctx context.Context, id string) (structure.LocationDevices, error)
	LocationFunctions(ctx context.Context, id string) ([]structure.Entry, error)
	LocationTree(ctx context.Context, force bool) structure.TreeSnapshot
	Location(ctx context.Context, id string) (structure.Entry, error)
	ChildLocations(ctx context.Context, id string) ([]structure.Entry, error)
}

// area is one of the structure pages.
type area struct {
	// Key is the navigation key and the name of the Retry button; Path the
	// page, Label its title and Noun the plural for texts.
	Key, Path, Label, Noun, Subtitle string
}

var (
	devicesArea   = area{Key: "devices", Path: "/devices", Label: "Devices", Noun: "devices", Subtitle: "KNX devices of the installation."}
	locationsArea = area{Key: "locations", Path: "/locations", Label: "Locations", Noun: "locations", Subtitle: "Buildings, floors and rooms."}
	functionsArea = area{Key: "functions", Path: "/functions", Label: "Functions", Noun: "functions", Subtitle: "Functions of the installation and their datapoints."}
)

func structureFailureMessage(a area, err error) string {
	if errors.Is(err, structure.ErrChanged) {
		return fmt.Sprintf("The %s changed while they were read.", a.Noun)
	}
	return dashboard.Message(err)
}

func structureCanRetry(err error) bool {
	return errors.Is(err, structure.ErrChanged) || dashboard.CanRetry(err)
}

// StructureView is the content of a structure page.
type StructureView struct {
	Area area
	Snap structure.Snapshot[structure.Entry]
	Loc  *time.Location
}

func newStructureView(a area, snap structure.Snapshot[structure.Entry], loc *time.Location) StructureView {
	return StructureView{Area: a, Snap: snap, Loc: loc}
}

// FragmentPath is where app.js reloads the live part from.
func (v StructureView) FragmentPath() string { return "/fragments/" + v.Area.Key }

// Failed reports that nothing was read because the scan failed.
func (v StructureView) Failed() bool {
	return !v.Snap.Pending && len(v.Snap.Items) == 0 && !v.Snap.Complete && v.Snap.Err != nil
}

// Partial reports that only a part of the resources was read.
func (v StructureView) Partial() bool {
	return !v.Snap.Pending && !v.Snap.Complete && len(v.Snap.Items) > 0
}

// Outdated reports that the set is a complete older one that could not be
// refreshed.
func (v StructureView) Outdated() bool { return v.Snap.Complete && v.Snap.Err != nil }

// Waiting reports that the live part should ask again soon: a scan runs.
func (v StructureView) Waiting() bool { return v.Snap.Pending || v.Snap.Scanning }

// Problem is what the panel shows when nothing was read.
func (v StructureView) Problem() metricState {
	return metricState{Key: v.Area.Key, Message: v.ErrorMessage(), CanRetry: v.CanRetry()}
}

func (v StructureView) ErrorMessage() string { return structureFailureMessage(v.Area, v.Snap.Err) }

// CanRetry reports whether a retry can help after the failure.
func (v StructureView) CanRetry() bool { return structureCanRetry(v.Snap.Err) }

// ProgressValue and ProgressMax feed the progress bar; the maximum is 0 until
// the first page told the total.
func (v StructureView) ProgressValue() string { return strconv.Itoa(v.Snap.Loaded) }
func (v StructureView) ProgressMax() string   { return strconv.Itoa(v.Snap.Expected) }

// Progress says how far the scan is.
func (v StructureView) Progress() string {
	if v.Snap.Expected == 0 {
		return "Waiting for the gateway."
	}
	return fmt.Sprintf("Loaded %s of %s %s.", number(v.Snap.Loaded), number(v.Snap.Expected), v.Area.Noun)
}

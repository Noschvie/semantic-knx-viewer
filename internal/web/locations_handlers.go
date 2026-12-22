// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"
	"sync"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/structure"
)

func (h *handler) locations(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	meta := h.meta(r, locationsArea.Label, locationsArea.Key)
	meta.Status = h.Dashboard.Status(ctx, false)
	ts := h.Structure.LocationTree(ctx, false)
	h.render(w, r, LocationsPage(meta, newLocationsView(ts, parseTreeState(r.URL.Query()), h.Location)))
}

func (h *handler) locationsFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	ts := h.Structure.LocationTree(ctx, forced(r))
	h.render(w, r, locationsContent(newLocationsView(ts, parseTreeState(r.URL.Query()), h.Location)))
}

func (h *handler) location(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	// The status bar shares the page's time budget with the reads of the
	// location, so they run side by side.
	statusc := make(chan dashboard.Status, 1)
	go func() { statusc <- h.Dashboard.Status(ctx, false) }()
	view := h.readLocation(ctx, r.PathValue("id"), parseTreeState(r.URL.Query()))
	meta := h.meta(r, view.Heading(), locationsArea.Key)
	meta.Crumbs = view.Crumbs()
	meta.Status = <-statusc
	status := http.StatusOK
	if view.NotFound() {
		status = http.StatusNotFound
	}
	h.renderStatus(w, r, status, LocationPage(meta, view))
}

func (h *handler) locationFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	h.render(w, r, locationFragment(h.readLocation(ctx, r.PathValue("id"), parseTreeState(r.URL.Query()))))
}

// readLocation reads the location and its children from the gateway on every
// call, and takes its path from the shared tree. Only a location that was
// found gets the other reads.
func (h *handler) readLocation(ctx context.Context, id string, state treeState) LocationView {
	loc, err := h.Structure.Location(ctx, id)
	view := newLocationView(id, loc, err, h.Now(), state, h.Location)
	if err != nil {
		return view
	}
	var (
		wg          sync.WaitGroup
		children    []structure.Entry
		childrenErr error
		devices     structure.LocationDevices
		devicesErr  error
		functions   []structure.Entry
		functionErr error
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		children, childrenErr = h.Structure.ChildLocations(ctx, id)
	}()
	go func() {
		defer wg.Done()
		devices, devicesErr = h.Structure.LocationDevices(ctx, id)
	}()
	go func() {
		defer wg.Done()
		functions, functionErr = h.Structure.LocationFunctions(ctx, id)
	}()
	ts := h.Structure.LocationTree(ctx, false)
	wg.Wait()
	view.Devices = newDeviceList(devices, devicesErr)
	view.Functions = newRelatedList(functionsArea, functions, functionErr)
	return view.withChildren(children, childrenErr).withTree(ts)
}

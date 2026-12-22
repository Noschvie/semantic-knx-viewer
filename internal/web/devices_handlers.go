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

func (h *handler) devices(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	meta := h.meta(r, devicesArea.Label, devicesArea.Key)
	meta.Status = h.Dashboard.Status(ctx, false)
	snap := h.Structure.Devices(ctx, false)
	h.render(w, r, DevicesPage(meta, newDevicesView(snap, parseListState(r.URL.Query()), h.Location)))
}

func (h *handler) devicesFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	snap := h.Structure.Devices(ctx, forced(r))
	h.render(w, r, devicesContent(newDevicesView(snap, parseListState(r.URL.Query()), h.Location)))
}

func (h *handler) device(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	// The status bar shares the page's time budget with the read of the
	// device, so they run side by side.
	statusc := make(chan dashboard.Status, 1)
	go func() { statusc <- h.Dashboard.Status(ctx, false) }()
	view := h.readDevice(ctx, r.PathValue("id"), parseListState(r.URL.Query()))
	meta := h.meta(r, view.Heading(), devicesArea.Key)
	meta.Crumbs = view.Crumbs()
	meta.Status = <-statusc
	status := http.StatusOK
	if view.NotFound() {
		status = http.StatusNotFound
	}
	h.renderStatus(w, r, status, DevicePage(meta, view))
}

func (h *handler) deviceFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	h.render(w, r, deviceFragment(h.readDevice(ctx, r.PathValue("id"), parseListState(r.URL.Query()))))
}

// readDevice reads the device, its location and its datapoints from the
// gateway on every call, and looks the datapoints up in the shared datapoint
// list. Only a device that was found gets the other reads; a relation that
// fails leaves the rest of the page usable.
func (h *handler) readDevice(ctx context.Context, id string, state listState) DeviceView {
	dev, err := h.Structure.Device(ctx, id)
	view := newDeviceView(id, dev, err, h.Now(), state, h.Location)
	if err != nil {
		return view
	}
	var (
		wg      sync.WaitGroup
		list    []structure.DatapointRef
		listErr error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		e, err := h.Structure.DeviceLocation(ctx, id)
		view.Place = h.place(ctx, e, err)
	}()
	go func() {
		defer wg.Done()
		list, listErr = h.Structure.DeviceDatapoints(ctx, id)
	}()
	catalog := h.Datapoints.Snapshot(ctx, false)
	wg.Wait()
	view.Members = newMemberList(list, listErr, catalog)
	return view
}

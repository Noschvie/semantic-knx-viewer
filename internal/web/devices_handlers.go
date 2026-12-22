// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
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

// readDevice reads the device from the gateway on every call. Its location
// and datapoints follow with the relations (plan phase 8e).
func (h *handler) readDevice(ctx context.Context, id string, state listState) DeviceView {
	dev, err := h.Structure.Device(ctx, id)
	return newDeviceView(id, dev, err, h.Now(), state, h.Location)
}

// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"
)

func (h *handler) datapoints(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	meta := h.meta(r, "Datapoints", "datapoints")
	meta.Status = h.Dashboard.Status(ctx, false)
	snap := h.Datapoints.Snapshot(ctx, false)
	h.render(w, r, DatapointsPage(meta, newDatapointsView(snap, parseListState(r.URL.Query()), h.Location)))
}

func (h *handler) datapointsFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	snap := h.Datapoints.Snapshot(ctx, forced(r))
	h.render(w, r, datapointsContent(newDatapointsView(snap, parseListState(r.URL.Query()), h.Location)))
}

func (h *handler) datapoint(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	id := r.PathValue("id")
	dp, fetched, err := h.Datapoints.Get(ctx, id)
	view := newDatapointView(id, dp, fetched, err, parseListState(r.URL.Query()), h.Location)
	meta := h.meta(r, view.Heading(), "datapoints")
	meta.Crumbs = view.Crumbs()
	meta.Status = h.Dashboard.Status(ctx, false)
	if view.NotFound() {
		w.WriteHeader(http.StatusNotFound)
	}
	h.render(w, r, DatapointPage(meta, view))
}

func (h *handler) datapointFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	id := r.PathValue("id")
	dp, fetched, err := h.Datapoints.Get(ctx, id)
	h.render(w, r, datapointContent(newDatapointView(id, dp, fetched, err, parseListState(r.URL.Query()), h.Location)))
}

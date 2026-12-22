// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"
	"net/url"
	"sync"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/history"
	"github.com/noschvie/semantic-knx-viewer/internal/structure"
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
	state := parseListState(r.URL.Query())
	dp, fetched, err := h.Datapoints.Get(ctx, id)
	// The gateway also finds a datapoint by its datapointId or group address;
	// every datapoint has one page, under its resource ID (K2). The page of
	// the event table goes along.
	if err == nil && dp.ID != "" && dp.ID != id {
		http.Redirect(w, r, state.withEvents("/datapoints/"+url.PathEscape(dp.ID), state.Events), http.StatusFound)
		return
	}
	// The status bar and the semantic context do not wait for the history:
	// all share the page's time budget, so they are read side by side.
	statusc := make(chan dashboard.Status, 1)
	go func() { statusc <- h.Dashboard.Status(ctx, false) }()
	contextc := make(chan SemanticContext, 1)
	if err == nil {
		go func() { contextc <- h.readContext(ctx, id) }()
	}
	view := newDatapointView(id, dp, fetched, err, state, h.Location)
	if !view.NotFound() {
		// The requested ID: after a failed datapoint read dp is empty, and the
		// history's links and reload must still name the datapoint.
		view.History = h.historyView(ctx, id, dp, err, state, forced(r))
	}
	meta := h.meta(r, view.Heading(), "datapoints")
	meta.Crumbs = view.Crumbs()
	if err == nil {
		view.Context = <-contextc
	}
	meta.Status = <-statusc
	status := http.StatusOK
	if view.NotFound() {
		status = http.StatusNotFound
	}
	h.renderStatus(w, r, status, DatapointPage(meta, view))
}

func (h *handler) datapointFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	id := r.PathValue("id")
	dp, fetched, err := h.Datapoints.Get(ctx, id)
	view := newDatapointView(id, dp, fetched, err, parseListState(r.URL.Query()), h.Location)
	if err == nil {
		view.Context = h.readContext(ctx, id)
	}
	h.render(w, r, datapointFragment(view))
}

// readContext reads the device and the functions of a datapoint from the
// gateway; a relation that fails leaves the rest of the page usable.
func (h *handler) readContext(ctx context.Context, id string) SemanticContext {
	var (
		wg         sync.WaitGroup
		c          SemanticContext
		deviceErr  error
		functions  []structure.Entry
		functionEr error
		device     *structure.Entry
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		device, deviceErr = h.Structure.DatapointDevice(ctx, id)
	}()
	go func() {
		defer wg.Done()
		functions, functionEr = h.Structure.DatapointFunctions(ctx, id)
	}()
	wg.Wait()
	c.Device = RelatedOne{Entry: device, Err: deviceErr}
	c.Functions = newRelatedList(functionsArea, functions, functionEr)
	return c
}

// historyFragment is the reload of the events of the history, for the range
// in the query.
func (h *handler) historyFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	id := r.PathValue("id")
	dp, _, err := h.Datapoints.Get(ctx, id)
	h.render(w, r, historyContent(h.historyView(ctx, id, dp, err, parseListState(r.URL.Query()), forced(r))))
}

// historyView reads the history of a datapoint for the range of the request.
// An invalid range is not read at all.
func (h *handler) historyView(ctx context.Context, id string, dp datapoints.Datapoint, dpErr error, state listState, force bool) HistoryView {
	v := newHistoryView(id, state, h.Location, h.Now())
	if v.RangeErr != nil {
		return v
	}
	if dpErr != nil {
		v.ReadErr = dpErr
		return v
	}
	return v.withSnapshot(dp, h.History.Read(ctx, history.Query{ID: id, DPT: dp.DPT, Range: v.Range}, force))
}

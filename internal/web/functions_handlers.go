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

func (h *handler) functions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	meta := h.meta(r, functionsArea.Label, functionsArea.Key)
	meta.Status = h.Dashboard.Status(ctx, false)
	snap := h.Structure.Functions(ctx, false)
	h.render(w, r, FunctionsPage(meta, newFunctionsView(snap, parseListState(r.URL.Query()), h.Location)))
}

func (h *handler) functionsFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	snap := h.Structure.Functions(ctx, forced(r))
	h.render(w, r, functionsContent(newFunctionsView(snap, parseListState(r.URL.Query()), h.Location)))
}

func (h *handler) function(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	// The status bar shares the page's time budget with the reads of the
	// function, so they run side by side.
	statusc := make(chan dashboard.Status, 1)
	go func() { statusc <- h.Dashboard.Status(ctx, false) }()
	view := h.readFunction(ctx, r.PathValue("id"), parseListState(r.URL.Query()))
	meta := h.meta(r, view.Heading(), functionsArea.Key)
	meta.Crumbs = view.Crumbs()
	meta.Status = <-statusc
	status := http.StatusOK
	if view.NotFound() {
		status = http.StatusNotFound
	}
	h.renderStatus(w, r, status, FunctionPage(meta, view))
}

func (h *handler) functionFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	h.render(w, r, functionFragment(h.readFunction(ctx, r.PathValue("id"), parseListState(r.URL.Query()))))
}

// readFunction reads the function, its datapoints and its location from the
// gateway on every call, and looks the datapoints up in the shared datapoint
// list. Only a function that was found gets the other reads.
func (h *handler) readFunction(ctx context.Context, id string, state listState) FunctionView {
	fn, err := h.Structure.Function(ctx, id)
	view := newFunctionView(id, fn, err, h.Now(), state, h.Location)
	if err != nil {
		return view
	}
	var (
		wg      sync.WaitGroup
		list    []structure.FunctionDatapoint
		listErr error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		view.Location, view.LocationErr = h.Structure.FunctionLocation(ctx, id)
	}()
	go func() {
		defer wg.Done()
		list, listErr = h.Structure.FunctionDatapoints(ctx, id)
	}()
	catalog := h.Datapoints.Snapshot(ctx, false)
	wg.Wait()
	return view.withMembers(list, listErr, catalog)
}

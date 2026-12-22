// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"

	"github.com/noschvie/semantic-knx-viewer/internal/structure"
)

// read picks the set of the area.
func (h *handler) read(ctx context.Context, a area, force bool) structure.Snapshot[structure.Entry] {
	switch a.Key {
	case devicesArea.Key:
		return h.Structure.Devices(ctx, force)
	case locationsArea.Key:
		return h.Structure.Locations(ctx, force)
	default:
		return h.Structure.Functions(ctx, force)
	}
}

func (h *handler) structurePage(a area) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), pageWait)
		defer cancel()
		meta := h.meta(r, a.Label, a.Key)
		meta.Status = h.Dashboard.Status(ctx, false)
		snap := h.read(ctx, a, false)
		h.render(w, r, StructurePage(meta, newStructureView(a, snap, h.Location)))
	}
}

func (h *handler) structureFragment(a area) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
		defer cancel()
		snap := h.read(ctx, a, forced(r))
		h.render(w, r, structureContent(newStructureView(a, snap, h.Location)))
	}
}

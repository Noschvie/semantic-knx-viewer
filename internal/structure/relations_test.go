// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"errors"
	"testing"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

const (
	hausID     = "10c00000-0001-4000-8000-000000000001"
	wohnenID   = "10c00000-0004-4000-8000-000000000004"
	dimmerID   = "d0000000-0002-4000-8000-000000000002"
	binaerID   = "d0000000-0006-4000-8000-000000000006"
	etageID    = "f0000000-0001-4000-8000-000000000001"
	lichtWohID = "f0000000-0002-4000-8000-000000000002"
)

func TestRelationsOfAGatewayThatDeliversThem(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithRelations())
	s, _ := newService(t, gw)
	ids := gw.DatapointIDs()

	if loc, err := s.DeviceLocation(ctx(t), dimmerID); err != nil || loc == nil || loc.Name() != "Wohnen" {
		t.Errorf("device location = %v, err = %v", loc, err)
	}
	if loc, err := s.DeviceLocation(ctx(t), binaerID); err != nil || loc != nil {
		t.Errorf("unassigned device: location = %v, err = %v", loc, err)
	}
	if list, err := s.DeviceDatapoints(ctx(t), dimmerID); err != nil || len(list) != 2 || list[0].ID != ids[2] {
		t.Errorf("device datapoints = %+v, err = %v", list, err)
	}
	if dev, err := s.DatapointDevice(ctx(t), ids[0]); err != nil || dev == nil || dev.Name() != "BM OG Gang" {
		t.Errorf("datapoint device = %v, err = %v", dev, err)
	}
	if dev, err := s.DatapointDevice(ctx(t), ids[6]); err != nil || dev != nil {
		t.Errorf("datapoint without device = %v, err = %v", dev, err)
	}
	if list, err := s.DatapointFunctions(ctx(t), ids[2]); err != nil || len(list) != 2 || list[0].Name() != "Licht Küche" || list[1].Name() != "Licht Wohnen" {
		t.Errorf("datapoint functions = %+v, err = %v", list, err)
	}
	if list, err := s.LocationFunctions(ctx(t), wohnenID); err != nil || len(list) != 2 || list[0].Name() != "Jalousie Wohnen" {
		t.Errorf("location functions = %+v, err = %v", list, err)
	}
	if loc, err := s.FunctionLocation(ctx(t), lichtWohID); err != nil || loc == nil || loc.Name() != "Wohnen" {
		t.Errorf("function location = %v, err = %v", loc, err)
	}
}

func TestRelationsOfAGatewayWithoutThemAreNotAvailable(t *testing.T) {
	gw := gatewaytest.New(t)
	s, _ := newService(t, gw)
	ids := gw.DatapointIDs()

	if loc, err := s.DeviceLocation(ctx(t), dimmerID); loc != nil || err != nil {
		t.Errorf("device location = %v, err = %v", loc, err)
	}
	if dev, err := s.DatapointDevice(ctx(t), ids[0]); dev != nil || err != nil {
		t.Errorf("datapoint device = %v, err = %v", dev, err)
	}
	if _, err := s.DeviceDatapoints(ctx(t), dimmerID); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("device datapoints: err = %v", err)
	}
	if _, err := s.DatapointFunctions(ctx(t), ids[0]); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("datapoint functions: err = %v", err)
	}
	if _, err := s.LocationFunctions(ctx(t), wohnenID); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("location functions: err = %v", err)
	}
}

func TestEmptyDevicesOfALocationAreTrustedOnlyOnceTheRelationWorks(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithRelations())
	s, _ := newService(t, gw)

	// Haus has no device of its own, but another location does
	got, err := s.LocationDevices(ctx(t), hausID)
	if err != nil || len(got.Items) != 0 || !got.Reliable || got.Checking {
		t.Errorf("Haus = %+v, err = %v", got, err)
	}
	got, err = s.LocationDevices(ctx(t), wohnenID)
	if err != nil || !got.Reliable || len(got.Items) != 2 || got.Items[0].Name() != "Dimmaktor 1" || got.Items[1].Name() != "BM OG Gang" {
		t.Errorf("Wohnen = %+v, err = %v", got, err)
	}

	// the released gateway answers every location with an empty list
	old, _ := newService(t, gatewaytest.New(t))
	got, err = old.LocationDevices(ctx(t), wohnenID)
	if err != nil || len(got.Items) != 0 || got.Reliable || got.Checking {
		t.Errorf("old gateway = %+v, err = %v", got, err)
	}
}

func TestFailedProbeLeavesTheDevicesUndecided(t *testing.T) {
	gw := gatewaytest.New(t, gatewaytest.WithRelations())
	for i := 2; i <= 9; i++ {
		id := "10c00000-000" + string(rune('0'+i)) + "-4000-8000-00000000000" + string(rune('0'+i))
		gw.Always("GET /api/v2/locations/"+id+"/devices", gatewaytest.Respond(503))
	}
	s, _ := newService(t, gw)
	got, err := s.LocationDevices(ctx(t), hausID)
	if err != nil || got.Reliable || got.Checking {
		t.Errorf("Haus = %+v, err = %v", got, err)
	}
}

// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"fmt"
	"strings"
	"testing"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

func TestFunctionCountComesFromTheMeta(t *testing.T) {
	tests := []struct {
		meta string
		want int
		ok   bool
	}{
		{`{"groupAddressCount":5}`, 5, true},
		{`{"groupAddressCount":"7"}`, 7, true},
		{`{"groupAddressCount":-1}`, 0, false},
		{`{"groupAddressCount":"many"}`, 0, false},
		{`{}`, 0, false},
	}
	for _, tt := range tests {
		e := decodeEntry(gateway.Resource{ID: "x", Meta: []byte(tt.meta)})
		if e.GroupAddressCount != tt.want || e.HasCount != tt.ok {
			t.Errorf("%s: count = %d (%v), want %d (%v)", tt.meta, e.GroupAddressCount, e.HasCount, tt.want, tt.ok)
		}
	}
}

func TestSearchPagesAfterTheFilter(t *testing.T) {
	var items []Entry
	for i := 0; i < 120; i++ {
		items = append(items, decodeEntry(gateway.Resource{
			ID:         fmt.Sprintf("id-%03d", i),
			Attributes: []byte(fmt.Sprintf(`{"title":"Licht %03d"}`, i)),
			Meta:       []byte(fmt.Sprintf(`{"internalId":"F-%d"}`, 100+i)),
		}))
	}
	if p := Search(items, "", 3); p.Pages != 3 || p.Number != 3 || len(p.Items) != 20 || p.First != 101 || p.Last != 120 {
		t.Errorf("page = %+v", p)
	}
	if p := Search(items, "", 99); p.Number != 3 {
		t.Errorf("a page beyond the last must move to it: %+v", p)
	}
	for query, want := range map[string]int{"LICHT 05": 10, "f-105": 1, "ID-119": 1, "nothing": 0} {
		if p := Search(items, query, 1); p.Matches != want {
			t.Errorf("%q: %d matches, want %d", query, p.Matches, want)
		}
	}
	if p := Search(items, "nothing", 1); p.Pages != 1 || p.Number != 1 || p.First != 0 || len(p.Items) != 0 {
		t.Errorf("no matches: %+v", p)
	}
}

func TestFunctionDatapointsListsWhatTheGatewayNames(t *testing.T) {
	gw := gatewaytest.New(t)
	s, _ := newService(t, gw)
	first := s.Functions(ctx(t), false).Items[0]
	if first.Name() != "Etage" || !first.HasCount {
		t.Fatalf("first function = %+v", first)
	}

	list, err := s.FunctionDatapoints(ctx(t), first.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids := gw.DatapointIDs()
	if len(list) != 3 || list[0].ID != ids[0] || list[0].GA != "GA-1" || list[0].Name != "" || list[2].ID != gatewaytest.UnresolvedDatapointID {
		t.Errorf("datapoints = %+v", list)
	}
	route := "GET /api/v2/functions/" + first.ID + "/datapoints"
	if n := gw.Count(route); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
	if _, err := s.FunctionDatapoints(ctx(t), first.ID); err != nil || gw.Count(route) != 2 {
		t.Error("the list of a function must be read on every call")
	}
}

func TestFunctionLocationIsNotAvailableForNullAndNotFound(t *testing.T) {
	gw := gatewaytest.New(t)
	s, _ := newService(t, gw)
	id := s.Functions(ctx(t), false).Items[0].ID
	route := "GET /api/v2/functions/" + id + "/location"

	if loc, err := s.FunctionLocation(ctx(t), id); loc != nil || err != nil {
		t.Errorf("null: location = %v, err = %v", loc, err)
	}
	gw.Always(route, gatewaytest.Respond(404))
	if loc, err := s.FunctionLocation(ctx(t), id); loc != nil || err != nil {
		t.Errorf("404: location = %v, err = %v", loc, err)
	}
	gw.Always(route, gatewaytest.Respond(503))
	if _, err := s.FunctionLocation(ctx(t), id); gateway.KindOf(err) != gateway.KindServer {
		t.Errorf("503: err = %v", err)
	}
	gw.Always(route, gatewaytest.Raw(200, "application/vnd.api+json",
		`{"data":{"id":"loc-1","type":"location","attributes":{"title":"Wohnen"},"meta":{"internalId":"haus_wohnen"}}}`))
	if loc, err := s.FunctionLocation(ctx(t), id); err != nil || loc == nil || loc.Name() != "Wohnen" {
		t.Errorf("location = %v, err = %v", loc, err)
	}
}

func TestFunctionDetailReads(t *testing.T) {
	gw := gatewaytest.New(t)
	s, _ := newService(t, gw)
	id := s.Functions(ctx(t), false).Items[0].ID

	if f, err := s.Function(ctx(t), id); err != nil || f.Name() != "Etage" || f.GroupAddressCount != 2 {
		t.Errorf("function = %+v, err = %v", f, err)
	}
	for _, bad := range []string{"unknown", "", strings.Repeat("x", 300)} {
		if _, err := s.Function(ctx(t), bad); gateway.KindOf(err) != gateway.KindNotFound {
			t.Errorf("%.10q: err = %v, want not found", bad, err)
		}
		if _, err := s.FunctionDatapoints(ctx(t), bad); gateway.KindOf(err) != gateway.KindNotFound {
			t.Errorf("%.10q: datapoints err = %v, want not found", bad, err)
		}
	}
	if n := gw.Count("GET /api/v2/functions/" + strings.Repeat("x", 300)); n != 0 {
		t.Errorf("an overlong ID must not reach the gateway, %d requests", n)
	}
}

func TestTitleOfAFunctionDatapointMayBeAnObject(t *testing.T) {
	for raw, want := range map[string]string{`"GA-1"`: "GA-1", `{"title":"Switch"}`: "Switch", `42`: "", ``: ""} {
		if got := attributeTitle([]byte(raw)); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
}

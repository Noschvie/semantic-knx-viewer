// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"sort"
	"testing"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

func device(id, attrs string) Entry {
	return decodeDevice(gateway.Resource{ID: id, Attributes: []byte(attrs)})
}

func TestDecodeDevicePrefersTheStandardAttributes(t *testing.T) {
	e := device("x", `{"title":"A","individualAddress":"1.2.3","physAddr":"9.9.9","state":"Tested","core:state":"Other","core:mediaType":"IP","mediaType":""}`)
	if e.Device.Address != "1.2.3" || e.Device.State != "Tested" {
		t.Errorf("device = %+v", e.Device)
	}
	// an empty string counts as missing, so the vendor attribute is used
	if e.Device.MediaType != "IP" {
		t.Errorf("media type = %q", e.Device.MediaType)
	}
	e = device("x", `{"physAddr":"1.1.23","serialNumber":"","manufacturer":"MDT","lastModified":"2026-01-02T03:04:05Z"}`)
	if e.Device.Address != "1.1.23" || e.Device.SerialNumber != "" || e.Device.LastModified == "" {
		t.Errorf("device = %+v", e.Device)
	}
	if e := device("x", `{"physAddr":42,"manufacturer":["a"]}`); e.Device.Address != "" || e.Device.Manufacturer != "" {
		t.Errorf("odd members must be missing: %+v", e.Device)
	}
}

func TestParseAddress(t *testing.T) {
	for s, ok := range map[string]bool{"1.1.23": true, "0.0.0": true, "15.15.255": true, "": false, "1.1": false, "1.1.1.1": false, "a.b.c": false, "1.1.256": false, "-1.1.1": false} {
		if _, got := parseAddress(s); got != ok {
			t.Errorf("parseAddress(%q) = %v, want %v", s, got, ok)
		}
	}
}

func TestDevicesSortByAddressWithoutAddressLast(t *testing.T) {
	items := []Entry{
		device("a", `{"title":"Zeta","physAddr":"1.1.23"}`),
		device("b", `{"title":"Nowhere"}`),
		device("c", `{"title":"Beta","physAddr":"1.1.6"}`),
		device("d", `{"title":"Alpha","physAddr":"1.1.6"}`),
		device("e", `{"title":"Area two","physAddr":"2.0.1"}`),
		device("f", `{"title":"Odd","physAddr":"x.y.z"}`),
	}
	sort.Slice(items, func(i, j int) bool { return lessDevice(items[i], items[j]) })
	var got []string
	for _, e := range items {
		got = append(got, e.Name())
	}
	want := []string{"Alpha", "Beta", "Zeta", "Area two", "Nowhere", "Odd"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

func TestSearchFindsDevicesByTheirOwnProperties(t *testing.T) {
	items := []Entry{
		device("a", `{"title":"One","physAddr":"1.1.23","manufacturer":"MDT"}`),
		device("b", `{"title":"Two","physAddr":"1.1.4","serialNumber":"00AB12","orderNumber":"AKD-1"}`),
	}
	for query, want := range map[string]int{"1.1.23": 1, "mdt": 1, "00ab": 1, "akd-1": 1, "1.1.": 2, "one": 1, "nothing": 0} {
		if p := Search(items, query, 1); p.Matches != want {
			t.Errorf("%q: %d matches, want %d", query, p.Matches, want)
		}
	}
}

// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package gatewaytest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// The structure fixtures follow the answers of the real gateway as probed on
// 2026-12-22 (spec 4.5): device attributes with physAddr and an empty
// serialNumber, locations typed by meta.@type, functions without a location,
// the relation routes the gateway does not have yet answering 404, and
// /locations/{id}/devices always empty. They are a small set for the Go tests on
// purpose; e2e/mock-gateway.js has the counts of the reference installation
// (49 devices, 29 locations, 128 functions).

const (
	// DeviceCount, LocationCount and FunctionCount are the sizes of the
	// structure fixtures.
	DeviceCount   = 6
	LocationCount = 9
	FunctionCount = 4
)

func resource(id, kind string, attrs, meta map[string]any) map[string]any {
	return map[string]any{"id": id, "type": kind, "attributes": attrs, "meta": meta}
}

func structureID(kind string, n int) string {
	return fmt.Sprintf("%s-%04d-4000-8000-%012d", map[string]string{"device": "d0000000", "location": "10c00000", "function": "f0000000"}[kind], n, n)
}

func buildDevices() []map[string]any {
	titles := []string{"BM OG Gang", "Dimmaktor 1", "Taster Küche", "Taster Wohnen", "Wetterstation", "Binäreingang"}
	makers := []string{"ESYLUX", "MDT", "MDT", "Gira", "Elsner", "Weinzierl"}
	// BM OG Gang has 1.1.23, as at the reference installation, so numeric
	// order (last) differs from text order (second).
	addresses := []string{"1.1.23", "1.1.2", "1.1.3", "1.1.4", "1.1.5", "1.1.6"}
	out := make([]map[string]any, len(titles))
	for i, title := range titles {
		attrs := map[string]any{"title": title, "manufacturer": makers[i], "serialNumber": "", "physAddr": addresses[i], "mediaType": "Twisted Pair", "state": "Tested"}
		if i == 1 {
			attrs["serialNumber"] = "0004AB12"
			attrs["orderNumber"] = "AKD-0424.02"
		}
		out[i] = resource(structureID("device", i+1), "device", attrs,
			map[string]any{"@type": []string{"knx:device"}, "internalId": fmt.Sprintf("DI-%d", i+1), "uri": fmt.Sprintf("DI-%d", i+1)})
	}
	return out
}

// buildLocations has one building with two floors and six rooms; two rooms
// are named "Bad", one on each floor (locationParents has the hierarchy).
func buildLocations() []map[string]any {
	type loc struct{ title, subtype string }
	locs := []loc{
		{"Haus", "building"}, {"Erdgeschoss", "floor"}, {"Obergeschoss", "floor"},
		{"Wohnen", "room"}, {"Küche", "room"}, {"Bad", "room"},
		{"Schlafzimmer", "room"}, {"Bad", "room"}, {"Flur", "room"},
	}
	out := make([]map[string]any, len(locs))
	for i, l := range locs {
		out[i] = resource(structureID("location", i+1), "location",
			map[string]any{"title": l.title, "subtype": l.subtype},
			map[string]any{"@type": []string{"knx:" + l.subtype}, "internalId": fmt.Sprintf("haus_%d_%s", i+1, strings.ToLower(l.title)), "uri": nil})
	}
	return out
}

func buildFunctions() []map[string]any {
	titles := []string{"Etage", "Licht Wohnen", "Licht Küche", "Jalousie Wohnen"}
	out := make([]map[string]any, len(titles))
	for i, title := range titles {
		out[i] = resource(structureID("function", i+1), "function",
			map[string]any{"title": title},
			map[string]any{"@type": []string{"knx:function"}, "internalId": fmt.Sprintf("F-%d", 100+i), "uri": fmt.Sprintf("F-%d", 100+i), "groupAddressCount": i + 2})
	}
	return out
}

// structureRoute answers the routes of the structure collections and
// reports whether it handled the path.
func (s *Server) structureRoute(w http.ResponseWriter, r *http.Request) bool {
	const prefix = "/api/v2/"
	rest, ok := strings.CutPrefix(r.URL.Path, prefix)
	if !ok {
		return false
	}
	parts := strings.Split(rest, "/")
	var items []map[string]any
	switch parts[0] {
	case "devices":
		items = s.devices
	case "locations":
		items = s.locations
	case "functions":
		items = s.functions
	default:
		return false
	}
	switch len(parts) {
	case 1:
		writePage(w, r, items)
	case 2:
		for _, item := range items {
			if item["id"] == parts[1] {
				body, _ := json.Marshal(map[string]any{"data": item})
				writeJSON(w, http.StatusOK, "application/vnd.api+json", string(body))
				return true
			}
		}
		writeJSON(w, http.StatusNotFound, "application/vnd.api+json", errorBody(404, "Not Found", "Resource "+parts[1]+" not found"))
	default:
		// Only some relation routes exist: /locations/{id}/devices of a
		// known location is empty (gateway #119); childlocations and
		// parentlocation give the hierarchy (a building has a null parent);
		// /functions/{id}/datapoints lists the group addresses by their
		// datapointId and /functions/{id}/location is null (gateway #122).
		// Every other relation route answers 404 (gateway #120), unless the
		// fake was started WithRelations.
		if s.relations && s.relationRoute(w, r, parts) {
			return true
		}
		for _, item := range items {
			if item["id"] != parts[1] {
				continue
			}
			switch {
			case len(parts) == 3 && parts[0] == "locations" && parts[2] == "devices":
				writePage(w, r, nil)
				return true
			case len(parts) == 3 && parts[0] == "locations" && parts[2] == "childlocations":
				writePage(w, r, s.childLocations(parts[1]))
				return true
			case len(parts) == 3 && parts[0] == "locations" && parts[2] == "parentlocation":
				parent := "null"
				if p := s.parentLocation(parts[1]); p != nil {
					body, _ := json.Marshal(p)
					parent = string(body)
				}
				writeJSON(w, http.StatusOK, "application/vnd.api+json", `{"data":`+parent+`}`)
				return true
			case len(parts) == 3 && parts[0] == "functions" && parts[2] == "datapoints":
				writePage(w, r, s.functionDatapoints(parts[1]))
				return true
			case len(parts) == 3 && parts[0] == "functions" && parts[2] == "location":
				writeJSON(w, http.StatusOK, "application/vnd.api+json", `{"data":null}`)
				return true
			}
		}
		writeJSON(w, http.StatusNotFound, "application/vnd.api+json", errorBody(404, "Not Found", "no such route "+r.URL.Path))
	}
	return true
}

// The relations of WithRelations, by index into the fixtures.
var (
	// deviceLocations is the location of every device; -1 is none.
	deviceLocations = []int{3, 3, 4, 5, 6, -1}
	// functionLocations is the location of every function.
	functionLocations = []int{-1, 3, 4, 3}
)

// datapointDevice is the device of datapoint k: devices 0 to 2 have two
// datapoints each, the others and datapoint 6 and above have none.
func datapointDevice(k int) int {
	if k < 6 {
		return k / 2
	}
	return -1
}

// datapointFunctions are the functions of datapoint k: function i has the
// datapoints i and i+1.
func datapointFunctions(k, functions int) []int {
	var out []int
	for i := k - 1; i <= k; i++ {
		if i >= 0 && i < functions {
			out = append(out, i)
		}
	}
	return out
}

func indexOf(list []map[string]any, id string) int {
	for i, item := range list {
		if item["id"] == id {
			return i
		}
	}
	return -1
}

func writeOne(w http.ResponseWriter, item map[string]any) {
	body := "null"
	if item != nil {
		raw, _ := json.Marshal(item)
		body = string(raw)
	}
	writeJSON(w, http.StatusOK, "application/vnd.api+json", `{"data":`+body+`}`)
}

// relationRoute answers the relation routes of gateway #119, #120 and #122
// for the fixtures, and reports whether it handled the path. Unknown IDs
// answer 404, a single-valued relation without an assignment answers null.
func (s *Server) relationRoute(w http.ResponseWriter, r *http.Request, parts []string) bool {
	if len(parts) != 3 {
		return false
	}
	switch kind, id, relation := parts[0], parts[1], parts[2]; {
	case kind == "devices" && relation == "location":
		i := indexOf(s.devices, id)
		if i < 0 {
			return false
		}
		var loc map[string]any
		if l := deviceLocations[i]; l >= 0 {
			loc = s.locations[l]
		}
		writeOne(w, loc)
	case kind == "devices" && relation == "datapoints":
		i := indexOf(s.devices, id)
		if i < 0 {
			return false
		}
		var out []map[string]any
		for k, dp := range s.datapoints {
			if datapointDevice(k) == i {
				out = append(out, dp)
			}
		}
		writePage(w, r, out)
	case kind == "datapoints" && relation == "device":
		k := indexOf(s.datapoints, id)
		if k < 0 {
			return false
		}
		var dev map[string]any
		if d := datapointDevice(k); d >= 0 {
			dev = s.devices[d]
		}
		writeOne(w, dev)
	case kind == "datapoints" && relation == "functions":
		k := indexOf(s.datapoints, id)
		if k < 0 {
			return false
		}
		var out []map[string]any
		for _, f := range datapointFunctions(k, len(s.functions)) {
			out = append(out, s.functions[f])
		}
		writePage(w, r, out)
	case kind == "locations" && relation == "devices":
		i := indexOf(s.locations, id)
		if i < 0 {
			return false
		}
		var out []map[string]any
		for d, l := range deviceLocations {
			if l == i {
				out = append(out, s.devices[d])
			}
		}
		writePage(w, r, out)
	case kind == "locations" && relation == "functions":
		i := indexOf(s.locations, id)
		if i < 0 {
			return false
		}
		var out []map[string]any
		for f, l := range functionLocations {
			if l == i {
				out = append(out, s.functions[f])
			}
		}
		writePage(w, r, out)
	case kind == "functions" && relation == "location":
		i := indexOf(s.functions, id)
		if i < 0 {
			return false
		}
		var loc map[string]any
		if l := functionLocations[i]; l >= 0 {
			loc = s.locations[l]
		}
		writeOne(w, loc)
	default:
		return false
	}
	return true
}

// datapointRelation answers /datapoints/{id}/device and /functions of the
// fixtures; the datapoint routes are not part of structureRoute.
func (s *Server) datapointRelation(w http.ResponseWriter, r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v2/"), "/")
	if len(parts) != 3 || (parts[2] != "device" && parts[2] != "functions") {
		return false
	}
	if !s.relationRoute(w, r, parts) {
		writeJSON(w, http.StatusNotFound, "application/vnd.api+json", errorBody(404, "Not Found", parts[1]+" not found"))
	}
	return true
}

// locationParents gives the index of the parent of every location of
// buildLocations; -1 is the building, which has none.
var locationParents = []int{-1, 0, 0, 1, 1, 1, 2, 2, 2}

// childLocations lists the locations below a location the way the gateway
// does: as location resources.
func (s *Server) childLocations(id string) []map[string]any {
	var out []map[string]any
	for i, l := range s.locations {
		if l["id"] == id {
			for k, parent := range locationParents {
				if parent == i {
					out = append(out, s.locations[k])
				}
			}
		}
	}
	return out
}

// parentLocation is the location above a location, nil for the building.
func (s *Server) parentLocation(id string) map[string]any {
	for i, l := range s.locations {
		if l["id"] == id && locationParents[i] >= 0 {
			return s.locations[locationParents[i]]
		}
	}
	return nil
}

// UnresolvedDatapointID is the ID of a datapoint that the first function lists
// but the datapoint collection does not have.
const UnresolvedDatapointID = "dead0000-0000-4000-8000-000000000000"

// functionDatapoints lists the datapoints of a function the way the gateway
// does: the resource ID and the datapointId as plain-string attributes. The
// first function has two datapoints of the collection and one that is not in
// it; function i has the datapoints i and i+1.
func (s *Server) functionDatapoints(id string) []map[string]any {
	for i, f := range s.functions {
		if f["id"] != id {
			continue
		}
		var out []map[string]any
		for k := i; k <= i+1 && k < len(s.datapoints); k++ {
			dp := s.datapoints[k]
			title, _ := dp["meta"].(map[string]any)["datapointId"].(string)
			out = append(out, map[string]any{"id": dp["id"], "type": "datapoint", "attributes": title})
		}
		if i == 0 {
			out = append(out, map[string]any{"id": UnresolvedDatapointID, "type": "datapoint", "attributes": "GA-999"})
		}
		return out
	}
	return nil
}

func writePage(w http.ResponseWriter, r *http.Request, items []map[string]any) {
	number := intParam(r, "page[number]", 0, 0, 1<<20)
	size := intParam(r, "page[size]", 100, 1, 1000)
	from := min(number*size, len(items))
	to := min(from+size, len(items))
	page := append([]map[string]any{}, items[from:to]...)
	body, _ := json.Marshal(map[string]any{
		"meta": map[string]any{"collection": map[string]int{"number": number, "size": size, "total": len(items)}},
		"data": page,
	})
	writeJSON(w, http.StatusOK, "application/vnd.api+json", string(body))
}

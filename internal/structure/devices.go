// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

// DeviceFields are the properties only a device has. Every one is empty when
// the gateway did not deliver it; an empty string counts as missing.
type DeviceFields struct {
	// Address is the individual address: attributes.individualAddress, and
	// while the gateway delivers only physAddr (spec 4.5), that value.
	Address      string
	Manufacturer string
	OrderNumber  string
	SerialNumber string
	MediaType    string
	State        string
	LastModified string
	// LastDownloaded is as delivered; the page formats it if it is a time.
	LastDownloaded string
}

// address is an individual address as numbers, for sorting.
type address [3]int

// decodeDevice reads a device: the common entry plus its own properties. The
// status and the medium may be the vendor attributes core:state and
// core:mediaType.
func decodeDevice(r gateway.Resource) Entry {
	e := decodeEntry(r)
	var attrs map[string]json.RawMessage
	_ = json.Unmarshal(r.Attributes, &attrs)
	text := func(keys ...string) string {
		for _, k := range keys {
			if s := clean(str(attrs[k]), maxTextRunes); s != "" {
				return s
			}
		}
		return ""
	}
	e.Device = DeviceFields{
		Address:        text("individualAddress", "physAddr"),
		Manufacturer:   text("manufacturer"),
		OrderNumber:    text("orderNumber"),
		SerialNumber:   text("serialNumber"),
		MediaType:      text("mediaType", "core:mediaType"),
		State:          text("state", "core:state"),
		LastModified:   text("lastModified"),
		LastDownloaded: text("lastDownloaded"),
	}
	e.addr, e.hasAddr = parseAddress(e.Device.Address)
	e.extraLower = []string{
		strings.ToLower(e.Device.Address),
		strings.ToLower(e.Device.Manufacturer),
		strings.ToLower(e.Device.OrderNumber),
		strings.ToLower(e.Device.SerialNumber),
	}
	return e
}

// parseAddress reads "area.line.device"; anything else has no position in the
// order of addresses.
func parseAddress(s string) (address, bool) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return address{}, false
	}
	var a address
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 255 {
			return address{}, false
		}
		a[i] = n
	}
	return a, true
}

// lessDevice orders by individual address (area, line, device, numerically),
// devices without a usable address last, then by name.
func lessDevice(a, b Entry) bool {
	if a.hasAddr != b.hasAddr {
		return a.hasAddr
	}
	if a.hasAddr && a.addr != b.addr {
		for i := range a.addr {
			if a.addr[i] != b.addr[i] {
				return a.addr[i] < b.addr[i]
			}
		}
	}
	return lessEntry(a, b)
}

// Device reads one device by its public resource ID. It is not cached: the
// detail page asks for what is there now. An unknown ID is a
// gateway.KindNotFound error.
func (s *Service) Device(ctx context.Context, id string) (Entry, error) {
	if err := s.checkID(id); err != nil {
		return Entry{}, err
	}
	doc, err := s.src.GetResource(ctx, gateway.Path("devices", id), nil)
	if err != nil {
		return Entry{}, err
	}
	return decodeDevice(doc.Data), nil
}

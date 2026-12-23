// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package live

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxTextRunes = 200
	// The frame limit of the connection bounds a message; this bounds the
	// work for one that is full of tiny entries.
	maxEventsPerMessage = 1000
)

// Event is one value change the gateway reported.
type Event struct {
	// ID is the public resource ID, the same as in the datapoint list (K2).
	ID string
	// GA, DPT and DatapointID come from meta; "" if not delivered.
	GA          string
	DPT         string
	DatapointID string
	// ValueType is attributes.valueType.
	ValueType string
	// Value is the raw JSON of attributes.value.
	Value json.RawMessage
	// Timestamp is the time of the change at the gateway; zero if the
	// gateway sent none or an unreadable one.
	Timestamp time.Time
}

// HasValue reports whether the event carries a value. null is not 0.
func (e Event) HasValue() bool {
	raw := bytes.TrimSpace(e.Value)
	return len(raw) != 0 && string(raw) != "null"
}

// MessageType is the kind of a message from the gateway.
type MessageType int

const (
	// MessageWelcome is sent once after the upgrade.
	MessageWelcome MessageType = iota + 1
	// MessageSubscribed answers a subscribe request.
	MessageSubscribed
	// MessageUpdate carries value changes.
	MessageUpdate
	// MessageError reports a failed request; the connection stays open.
	MessageError
)

// Message is a decoded message from the gateway. Heartbeats and message types
// the viewer does not use are not returned.
type Message struct {
	Type MessageType
	// Events are the value changes of an update.
	Events []Event
	// Subscribed is the number of datapoints newly subscribed by a request.
	Subscribed int
	// Status is the HTTP-like status of an error message, 0 if it names none.
	// Its text is not kept: it may quote what the viewer sent.
	Status int
}

// decodeMessage returns the message and whether the viewer uses its type.
func decodeMessage(data []byte) (Message, bool) {
	var envelope struct {
		Type   string            `json:"type"`
		Data   json.RawMessage   `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	if json.Unmarshal(data, &envelope) != nil {
		return Message{}, false
	}

	switch envelope.Type {
	case "welcome":
		return Message{Type: MessageWelcome}, true
	case "subscribed":
		var items []json.RawMessage
		_ = json.Unmarshal(envelope.Data, &items)
		return Message{Type: MessageSubscribed, Subscribed: len(items)}, true
	case "update":
		return Message{Type: MessageUpdate, Events: decodeEvents(envelope.Data)}, true
	case "error":
		msg := Message{Type: MessageError}
		if len(envelope.Errors) > 0 {
			var first struct {
				Status json.RawMessage `json:"status"`
			}
			_ = json.Unmarshal(envelope.Errors[0], &first)
			msg.Status = statusOf(first.Status)
		}
		return msg, true
	}
	return Message{}, false
}

// statusOf reads a status the gateway sends as a string ("403").
func statusOf(raw json.RawMessage) int {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		var n int
		if json.Unmarshal(raw, &n) != nil {
			return 0
		}
		return n
	}
	n := 0
	for _, r := range text {
		if r < '0' || r > '9' || n > 999 {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// decodeEvents reads the data of an update: a list of datapoint resources,
// or a single one. An entry without an ID cannot be assigned to a datapoint
// and is dropped; so is any other resource type.
func decodeEvents(raw json.RawMessage) []Event {
	raw = bytes.TrimSpace(raw)
	var items []json.RawMessage
	switch {
	case bytes.HasPrefix(raw, []byte("[")):
		if json.Unmarshal(raw, &items) != nil {
			return nil
		}
	case bytes.HasPrefix(raw, []byte("{")):
		items = []json.RawMessage{raw}
	}
	if len(items) > maxEventsPerMessage {
		items = items[:maxEventsPerMessage]
	}

	var events []Event
	for _, item := range items {
		var resource struct {
			ID         string                     `json:"id"`
			Type       string                     `json:"type"`
			Attributes map[string]json.RawMessage `json:"attributes"`
			Meta       map[string]json.RawMessage `json:"meta"`
		}
		if json.Unmarshal(item, &resource) != nil || resource.ID == "" ||
			(resource.Type != "" && resource.Type != "datapoint") {
			continue
		}
		e := Event{
			ID:          clean(resource.ID),
			GA:          clean(text(resource.Meta["ga"])),
			DPT:         clean(text(resource.Meta["dpt"])),
			DatapointID: clean(text(resource.Meta["datapointId"])),
			ValueType:   clean(text(resource.Attributes["valueType"])),
			Value:       bytes.Clone(resource.Attributes["value"]),
		}
		if ts := text(resource.Attributes["timestamp"]); ts != "" {
			if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
				e.Timestamp = t
			}
		}
		events = append(events, e)
	}
	return events
}

func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// clean makes gateway text safe to show on one line and bounds its length.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxTextRunes {
		s = string([]rune(s)[:maxTextRunes]) + "…"
	}
	return s
}

// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package datapoints

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Display is how a current value is shown. The gateway sends numbers and
// booleans mostly as strings and no units (spec 4.1), so a value is only
// interpreted for the types of the table below, only when it is plainly valid
// and only when the type did not change since the value was captured. In every
// other case the original value is shown as it is.
type Display struct {
	// Present is false without a current value: no state, or null. That is
	// neither 0 nor an error.
	Present bool
	// Text is the value to show, with a label or a unit when those are known.
	Text string
	// Original is the value as the gateway sent it.
	Original string
	// Interpreted is true when Text differs from Original by a label or unit.
	Interpreted bool
	// Note explains why the value was left uninterpreted although its type
	// is known, e.g. a changed DPT.
	Note string
}

// nbsp keeps a unit on the line of its number.
const nbsp = "\u00a0"

// rule is the display of one DPT: either numeric with a unit and a plausible
// range, or binary with the words for 0 and 1.
type rule struct {
	unit     string
	min, max float64
	labels   [2]string
}

// The agreed common types (spec 3.6, "Common DPTs and units"). Subtypes of
// 1.x not listed here show 0 and 1 as sent: their meaning differs per
// subtype, so a guessed label could mislead.
var (
	numericRules = map[string]rule{
		"5.001": {unit: "%", min: 0, max: 100},
		"9.001": {unit: "°C", min: -273, max: 670760},
		"9.004": {unit: "lx", min: 0, max: 670760},
		"9.007": {unit: "%", min: 0, max: 100},
	}
	binaryRules = map[string]rule{
		"1.001": {labels: [2]string{"Off", "On"}},
		"1.002": {labels: [2]string{"False", "True"}},
		"1.003": {labels: [2]string{"Disabled", "Enabled"}},
		"1.009": {labels: [2]string{"Open", "Closed"}},
	}
	numberPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
)

// Display formats the current value.
func (d Datapoint) Display() Display {
	if !d.HasValue() {
		return Display{}
	}
	original, structured := originalText(d.Value, d.ValueType)
	out := Display{Present: true, Text: original, Original: original}
	if original == "" {
		out.Text = "(empty)"
	}

	// A changed DPT is noted for every value, structured ones included.
	switch {
	case d.DPT == "":
		return out
	case d.DPTAtCapture != "" && d.DPTAtCapture != d.DPT:
		out.Note = "The value was captured as DPT " + d.DPTAtCapture + ", the mapping is DPT " + d.DPT +
			" now. It is shown as received, not interpreted."
		return out
	case structured:
		return out
	}

	if text, ok := interpret(d.DPT, original); ok {
		out.Text = text
		out.Interpreted = text != original
	}
	return out
}

func interpret(dpt, original string) (string, bool) {
	if r, ok := binaryRules[dpt]; ok {
		switch strings.ToLower(original) {
		case "0", "false":
			return r.labels[0], true
		case "1", "true":
			return r.labels[1], true
		}
		return "", false
	}
	r, ok := numericRules[dpt]
	if !ok || !numberPattern.MatchString(original) {
		return "", false
	}
	n, err := strconv.ParseFloat(original, 64)
	if err != nil || math.IsInf(n, 0) || math.IsNaN(n) || n < r.min || n > r.max {
		return "", false
	}
	return original + nbsp + r.unit, true
}

// originalText is the value as text. structured is true for arrays and
// objects, also when the gateway delivers them as a JSON-encoded string for
// valueType "object"; a string that does not parse stays as it is.
func originalText(raw json.RawMessage, valueType string) (text string, structured bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return clean(string(raw), maxValueRunes), false
	}
	switch v := v.(type) {
	case string:
		if valueType == "object" {
			if compact, ok := compactStructured(v); ok {
				return clean(compact, maxValueRunes), true
			}
		}
		return clean(v, maxValueRunes), false
	case json.Number:
		return clean(v.String(), maxValueRunes), false
	case bool:
		return strconv.FormatBool(v), false
	}
	compact, _ := compactStructured(string(raw))
	return clean(compact, maxValueRunes), true
}

// compactStructured returns s as compact JSON if it is a JSON array or
// object.
func compactStructured(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || (s[0] != '[' && s[0] != '{') {
		return s, false
	}
	var out bytes.Buffer
	if json.Compact(&out, []byte(s)) != nil {
		return s, false
	}
	return out.String(), true
}

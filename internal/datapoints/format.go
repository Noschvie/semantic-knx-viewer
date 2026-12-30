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
// range, or binary or relative control with the words for its two states.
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
	// Relative control: the words for increase false and true.
	controlRules = map[string]rule{
		"3.007": {labels: [2]string{"Darker", "Brighter"}},
		"3.008": {labels: [2]string{"Up", "Down"}},
	}
	numberPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
)

// Display formats the current value.
func (d Datapoint) Display() Display {
	if !d.HasValue() {
		return Display{}
	}
	return DisplayValue(d.Value, d.ValueType, d.DPT, d.DPTAtCapture)
}

// DisplayValue formats one value of the DPT dpt, which was captured as
// dptAtCapture ("" if the gateway did not say). The history uses it for the
// stored events, the detail page for the current value.
func DisplayValue(raw json.RawMessage, valueType, dpt, dptAtCapture string) Display {
	if isNull(raw) {
		return Display{}
	}
	original, structured := originalText(raw, valueType)
	out := Display{Present: true, Text: original, Original: original}
	if original == "" {
		out.Text = "(empty)"
	}

	// A changed DPT is noted for every value, structured ones included.
	switch {
	case dpt == "":
		return out
	case dptAtCapture != "" && dptAtCapture != dpt:
		out.Note = "The value was captured as DPT " + dptAtCapture + ", the mapping is DPT " + dpt +
			" now. It is shown as received, not interpreted."
		return out
	case structured && !isControl(dpt):
		return out
	}

	if text, ok := interpret(dpt, original); ok {
		out.Text = text
		out.Interpreted = text != original
	}
	return out
}

func interpret(dpt, original string) (string, bool) {
	if isControl(dpt) {
		return interpretControl(dpt, original)
	}
	if r, ok := binaryRules[dpt]; ok {
		switch strings.ToLower(original) {
		case "0", "false":
			return r.labels[0], true
		case "1", "true":
			return r.labels[1], true
		}
		return "", false
	}
	if _, ok := numericRules[dpt]; !ok {
		return "", false
	}
	if _, ok := ParseNumber(dpt, original); !ok {
		return "", false
	}
	return original + nbsp + numericRules[dpt].unit, true
}

func isControl(dpt string) bool {
	_, ok := controlRules[dpt]
	return ok
}

// interpretControl reads {"increase":true,"stepCode":1}, the form in which the
// gateway sends relative dimming and blinds control. It works on the text,
// because the history delivers the object as a plain string (valueType
// "string"). Step code 0 is a stop, whatever the direction says. Anything else,
// such as the raw number of older events, is not interpreted.
func interpretControl(dpt, original string) (string, bool) {
	var fields map[string]any
	if json.Unmarshal([]byte(original), &fields) != nil || len(fields) != 2 {
		return "", false
	}
	increase, ok1 := fields["increase"].(bool)
	step, ok2 := fields["stepCode"].(float64)
	if !ok1 || !ok2 || step < 0 || step > 7 || step != math.Trunc(step) {
		return "", false
	}
	switch {
	case step == 0:
		return "Stop", true
	case increase:
		return controlRules[dpt].labels[1], true
	}
	return controlRules[dpt].labels[0], true
}

// Kind is what a chart can show of a DPT.
type Kind int

const (
	// KindOther has no chart: text, objects, unknown types.
	KindOther Kind = iota
	// KindNumeric is a type of the numeric table, with a unit.
	KindNumeric
	// KindBinary is a switching type (1.x).
	KindBinary
)

// KindOf classifies a DPT such as "9.001".
func KindOf(dpt string) Kind {
	if _, ok := numericRules[dpt]; ok {
		return KindNumeric
	}
	if main, sub, ok := strings.Cut(dpt, "."); ok && main == "1" && sub != "" && strings.Trim(sub, "0123456789") == "" {
		return KindBinary
	}
	return KindOther
}

// Unit is the unit of a numeric DPT of the table, "" for any other.
func Unit(dpt string) string { return numericRules[dpt].unit }

// BinaryLabels are the words for 0 and 1 of a switching DPT: the labels of the
// table where the meaning is certain, else the digits as sent.
func BinaryLabels(dpt string) (off, on string) {
	if r, ok := binaryRules[dpt]; ok {
		return r.labels[0], r.labels[1]
	}
	return "0", "1"
}

// ParseNumber reads text as a number of the numeric DPT dpt: only for a DPT of
// the table, only a plain finite number and only within the range the DPT
// allows. Any other text is not reinterpreted.
func ParseNumber(dpt, text string) (float64, bool) {
	r, ok := numericRules[dpt]
	if !ok || !numberPattern.MatchString(text) {
		return 0, false
	}
	n, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsInf(n, 0) || math.IsNaN(n) || n < r.min || n > r.max {
		return 0, false
	}
	return n, true
}

// ParseBinary reads 0, 1, false and true.
func ParseBinary(text string) (on, ok bool) {
	switch strings.ToLower(text) {
	case "0", "false":
		return false, true
	case "1", "true":
		return true, true
	}
	return false, false
}

// CleanText makes gateway text safe to show on one line and bounds its length.
func CleanText(s string, limit int) string { return clean(s, limit) }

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

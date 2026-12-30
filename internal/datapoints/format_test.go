// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package datapoints

import (
	"encoding/json"
	"strings"
	"testing"
)

func withValue(dpt, raw string) Datapoint {
	return Datapoint{DPT: dpt, DPTAtCapture: dpt, HasState: true, Value: json.RawMessage(raw)}
}

func TestDisplayInterpretsOnlyWhatTheTableKnows(t *testing.T) {
	tests := []struct {
		name         string
		dp           Datapoint
		text         string
		interpreted  bool
		original     string
		withoutValue bool
	}{
		{"switch on", withValue("1.001", `"1"`), "On", true, "1", false},
		{"switch off, boolean", withValue("1.001", `false`), "Off", true, "false", false},
		{"bool", withValue("1.002", `"true"`), "True", true, "true", false},
		{"enable", withValue("1.003", `0`), "Disabled", true, "0", false},
		{"window", withValue("1.009", `"1"`), "Closed", true, "1", false},
		{"unknown binary dpt as sent", withValue("1.018", `"1"`), "1", false, "1", false},
		{"binary garbage as sent", withValue("1.001", `"maybe"`), "maybe", false, "maybe", false},
		{"percent", withValue("5.001", `"62"`), "62\u00a0%", true, "62", false},
		{"percent out of range", withValue("5.001", `"162"`), "162", false, "162", false},
		{"temperature", withValue("9.001", `"21.4"`), "21.4\u00a0°C", true, "21.4", false},
		{"temperature below absolute zero", withValue("9.001", `-300`), "-300", false, "-300", false},
		{"lux", withValue("9.004", `120`), "120\u00a0lx", true, "120", false},
		{"lux negative", withValue("9.004", `-1`), "-1", false, "-1", false},
		{"humidity", withValue("9.007", `"45.5"`), "45.5\u00a0%", true, "45.5", false},
		{"number garbage", withValue("9.001", `"warm"`), "warm", false, "warm", false},
		{"number with spaces is trimmed", withValue("9.001", `" 21"`), "21\u00a0°C", true, "21", false},
		{"hex is no number", withValue("9.001", `"0x10"`), "0x10", false, "0x10", false},
		{"infinity", withValue("9.001", `"Infinity"`), "Infinity", false, "Infinity", false},
		{"huge exponent", withValue("9.001", `"1e999"`), "1e999", false, "1e999", false},
		{"text", withValue("16.000", `"Hello"`), "Hello", false, "Hello", false},
		{"empty text", withValue("16.000", `""`), "(empty)", false, "", false},
		{"no dpt", withValue("", `"1"`), "1", false, "1", false},
		{"other dpt untouched", withValue("7.001", `"300"`), "300", false, "300", false},
		{"object as json string", Datapoint{DPT: "18.001", DPTAtCapture: "18.001", ValueType: "object", HasState: true, Value: json.RawMessage(`"[ \"3\", \"1\" ]"`)}, `["3","1"]`, false, `["3","1"]`, false},
		{"array", withValue("18.001", `[ "3", "1" ]`), `["3","1"]`, false, `["3","1"]`, false},
		{"object value", withValue("1.001", `{"a": 1}`), `{"a":1}`, false, `{"a":1}`, false},
		{"unparsable object string", Datapoint{DPT: "1.001", ValueType: "object", HasState: true, Value: json.RawMessage(`"{broken"`)}, "{broken", false, "{broken", false},
		{"null is no value", withValue("1.001", `null`), "", false, "", true},
		{"no state is no value", Datapoint{DPT: "1.009", HasState: false, Value: json.RawMessage(`"1"`)}, "", false, "", true},
		{"missing value", Datapoint{DPT: "5.001", HasState: true}, "", false, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.dp.Display()
			if got.Present == tt.withoutValue {
				t.Fatalf("Present = %v", got.Present)
			}
			if tt.withoutValue {
				if got.Text != "" {
					t.Errorf("Text = %q for a missing value", got.Text)
				}
				return
			}
			if got.Text != tt.text || got.Interpreted != tt.interpreted || got.Original != tt.original {
				t.Errorf("got %q (interpreted %v, original %q), want %q (%v, %q)",
					got.Text, got.Interpreted, got.Original, tt.text, tt.interpreted, tt.original)
			}
			if got.Note != "" {
				t.Errorf("unexpected note %q", got.Note)
			}
		})
	}
}

func TestRelativeControlIsReadable(t *testing.T) {
	const up, down, stop = `{"increase":true,"stepCode":1}`, `{"increase":false,"stepCode":7}`, `{"increase":true,"stepCode":0}`
	tests := []struct{ dpt, value, text string }{
		{"3.007", up, "Brighter"},
		{"3.007", down, "Darker"},
		{"3.007", stop, "Stop"},
		{"3.007", `{"increase":false,"stepCode":0}`, "Stop"},
		{"3.008", up, "Down"},
		{"3.008", down, "Up"},
		{"3.008", stop, "Stop"},
		// as received: older events, other subtypes, anything unexpected
		{"3.007", "9", "9"},
		{"3.007", "0", "0"},
		{"3.001", up, up},
		{"9.001", up, up},
		{"3.007", `{}`, `{}`},
		{"3.007", `{"increase":true}`, `{"increase":true}`},
		{"3.007", `{"increase":true,"stepCode":null}`, `{"increase":true,"stepCode":null}`},
		{"3.007", `{"increase":1,"stepCode":1}`, `{"increase":1,"stepCode":1}`},
		{"3.007", `{"increase":true,"stepCode":8}`, `{"increase":true,"stepCode":8}`},
		{"3.007", `{"increase":true,"stepCode":-1}`, `{"increase":true,"stepCode":-1}`},
		{"3.007", `{"increase":true,"stepCode":1.5}`, `{"increase":true,"stepCode":1.5}`},
		{"3.007", `{"increase":true,"stepCode":1,"x":1}`, `{"increase":true,"stepCode":1,"x":1}`},
		{"3.007", `[true,1]`, `[true,1]`},
	}
	for _, tt := range tests {
		quoted, err := json.Marshal(tt.value)
		if err != nil {
			t.Fatal(err)
		}
		// The current value and the live event are a JSON string with valueType
		// "object", the history sends the same string with valueType "string".
		for _, form := range []struct {
			valueType string
			raw       json.RawMessage
		}{{"object", quoted}, {"string", quoted}, {"object", json.RawMessage(tt.value)}} {
			got := DisplayValue(form.raw, form.valueType, tt.dpt, tt.dpt)
			if got.Text != tt.text || got.Original != tt.value || got.Interpreted != (tt.text != tt.value) || got.Note != "" {
				t.Errorf("DPT %s, %s %s: %+v, want %q", tt.dpt, form.valueType, form.raw, got, tt.text)
			}
		}
	}

	got := DisplayValue(json.RawMessage(up), "object", "3.007", "3.008")
	if got.Text != up || got.Interpreted || got.Note == "" {
		t.Errorf("a value captured under another DPT: %+v, want it as received with a note", got)
	}
	if KindOf("3.007") != KindOther {
		t.Error("DPT 3 has no chart")
	}
}

func TestChangedDPTIsNotInterpreted(t *testing.T) {
	dp := Datapoint{DPT: "1.001", DPTAtCapture: "1.018", HasState: true, Value: json.RawMessage(`"1"`)}
	got := dp.Display()
	if got.Text != "1" || got.Interpreted {
		t.Errorf("a value captured under another DPT is interpreted: %+v", got)
	}
	for _, want := range []string{"1.018", "1.001", "not interpreted"} {
		if !strings.Contains(got.Note, want) {
			t.Errorf("note %q lacks %q", got.Note, want)
		}
	}
}

func TestValuesAreCleanedAndBounded(t *testing.T) {
	dp := withValue("16.000", `"a\u0000b\nc`+strings.Repeat("x", 2000)+`"`)
	got := dp.Display()
	if strings.ContainsAny(got.Text, "\x00\n") {
		t.Errorf("control characters survive: %q", got.Text)
	}
	if !strings.HasSuffix(got.Text, "…") || len([]rune(got.Text)) != 1001 {
		t.Errorf("value has %d runes and is not marked as shortened", len([]rune(got.Text)))
	}
}

func TestChartHelpersKnowTheSameTypesAsTheDisplay(t *testing.T) {
	kinds := map[string]Kind{"9.001": KindNumeric, "5.001": KindNumeric, "1.001": KindBinary, "1.018": KindBinary,
		"1": KindOther, "1.": KindOther, "1.x": KindOther, "9.002": KindOther, "16.000": KindOther, "": KindOther}
	for dpt, want := range kinds {
		if got := KindOf(dpt); got != want {
			t.Errorf("KindOf(%q) = %v, want %v", dpt, got, want)
		}
	}
	if n, ok := ParseNumber("9.001", "21.5"); !ok || n != 21.5 {
		t.Errorf("ParseNumber = %v, %v", n, ok)
	}
	for _, bad := range []string{"", "warm", "NaN", "1e999", "-300", " 21", "0x10"} {
		if _, ok := ParseNumber("9.001", bad); ok {
			t.Errorf("ParseNumber accepted %q", bad)
		}
	}
	if _, ok := ParseNumber("16.000", "1"); ok {
		t.Error("ParseNumber accepted a DPT without a numeric rule")
	}
	if off, on := BinaryLabels("1.009"); off != "Open" || on != "Closed" {
		t.Errorf("labels = %q, %q", off, on)
	}
}

func TestChangedDPTIsNotedForStructuredValues(t *testing.T) {
	for _, dp := range []Datapoint{
		{DPT: "232.600", DPTAtCapture: "9.001", HasState: true, Value: json.RawMessage(`[3, 1]`)},
		{DPT: "232.600", DPTAtCapture: "9.001", HasState: true, ValueType: "object", Value: json.RawMessage(`"{\"r\":1}"`)},
	} {
		got := dp.Display()
		if got.Interpreted || !strings.Contains(got.Note, "captured as DPT 9.001") {
			t.Errorf("%s: %+v, want the value as received with the note", dp.Value, got)
		}
	}
}

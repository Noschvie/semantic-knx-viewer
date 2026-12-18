// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package history

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

var t0 = time.Date(2026, 12, 18, 6, 0, 0, 0, time.UTC)

func ev(offset time.Duration, value string, dpt string) Event {
	return Event{ID: offset.String() + value, Time: t0.Add(offset), Value: json.RawMessage(value), DPTAtCapture: dpt, GA: "1/2/3"}
}

func TestReadKeepsTheDPTOfTheEvent(t *testing.T) {
	tests := []struct {
		name      string
		e         Event
		dpt       string
		text      string
		changed   bool
		uncertain bool
	}{
		{"same DPT", ev(0, `"21.5"`, "9.001"), "9.001", "21.5\u00a0°C", false, false},
		{"DPT unknown to the gateway", ev(0, `"21.5"`, ""), "9.001", "21.5\u00a0°C", false, true},
		{"unknown DPT without interpretation is not uncertain", ev(0, `"hello"`, ""), "9.001", "hello", false, false},
		{"DPT changed", ev(0, `"1"`, "1.001"), "9.001", "1", true, false},
		{"imported event is shown as received", Event{Value: json.RawMessage(`"21.5"`), Imported: true}, "9.001", "21.5", false, true},
		{"binary label", ev(0, `true`, "1.001"), "1.001", "On", false, false},
	}
	for _, tt := range tests {
		got := Read(tt.e, tt.dpt)
		if got.Value.Text != tt.text || got.Changed != tt.changed || got.Uncertain != tt.uncertain {
			t.Errorf("%s: text %q changed %v uncertain %v, want %q %v %v", tt.name,
				got.Value.Text, got.Changed, got.Uncertain, tt.text, tt.changed, tt.uncertain)
		}
	}
}

func TestReadNullIsNoValue(t *testing.T) {
	for _, raw := range []string{`null`, ``} {
		if got := Read(Event{Value: json.RawMessage(raw)}, "9.001"); got.Value.Present {
			t.Errorf("value %q: Present", raw)
		}
	}
	if got := Read(ev(0, `0`, "9.001"), "9.001"); !got.Value.Present {
		t.Error("0 is a value")
	}
}

func TestSummarize(t *testing.T) {
	events := []Event{
		ev(0, `"1"`, "9.001"),
		ev(time.Minute, `"2"`, ""),
		ev(2*time.Minute, `"3"`, "1.001"),
		{Time: t0, Value: json.RawMessage(`null`), Imported: true},
	}
	got := Summarize(events, "9.001")
	want := Summary{Total: 4, Imported: 1, Unknown: 1, Changed: 1, Null: 1}
	if got != want {
		t.Errorf("summary = %+v, want %+v", got, want)
	}
}

func TestPlot(t *testing.T) {
	temp := []Event{ev(0, `"20"`, "9.001"), ev(time.Hour, `21.5`, "9.001"), ev(2*time.Hour, `"19"`, "")}
	p, why := NewPlot(temp, "9.001")
	if why != ChartOK || p.Kind != datapoints.KindNumeric || len(p.Points) != 3 || p.Min != 19 || p.Max != 21.5 || p.Unit != "°C" {
		t.Errorf("numeric: %+v, %q", p, why)
	}

	sw := []Event{ev(0, `true`, "1.001"), ev(time.Hour, `"0"`, "1.001"), ev(2*time.Hour, `1`, "")}
	p, why = NewPlot(sw, "1.001")
	if why != ChartOK || p.Kind != datapoints.KindBinary || p.On != "On" || p.Off != "Off" ||
		p.Points[0].Value != 1 || p.Points[1].Value != 0 || p.Points[2].Value != 1 {
		t.Errorf("binary: %+v, %q", p, why)
	}
	if p, _ = NewPlot([]Event{ev(0, `1`, "1.018")}, "1.018"); p.On != "1" || p.Off != "0" {
		t.Errorf("an unknown switching subtype keeps the digits: %q / %q", p.Off, p.On)
	}
}

func TestNoPlot(t *testing.T) {
	tests := []struct {
		name   string
		events []Event
		dpt    string
		want   NoChart
	}{
		{"text DPT", []Event{ev(0, `"on"`, "16.000")}, "16.000", NoChartType},
		{"no DPT", []Event{ev(0, `"1"`, "")}, "", NoChartType},
		{"no events", nil, "9.001", NoChartEmpty},
		{"DPT changed", []Event{ev(0, `"20"`, "9.001"), ev(time.Hour, `"1"`, "1.001")}, "9.001", NoChartChanged},
		{"null value", []Event{ev(0, `"20"`, "9.001"), ev(time.Hour, `null`, "9.001")}, "9.001", NoChartNull},
		{"unparsable string", []Event{ev(0, `"warm"`, "9.001")}, "9.001", NoChartInvalid},
		{"out of range", []Event{ev(0, `"-300"`, "9.001")}, "9.001", NoChartInvalid},
		{"percent above 100", []Event{ev(0, `"101"`, "5.001")}, "5.001", NoChartInvalid},
		{"not a binary value", []Event{ev(0, `"2"`, "1.001")}, "1.001", NoChartInvalid},
		{"object", []Event{ev(0, `{"a":1}`, "9.001")}, "9.001", NoChartInvalid},
	}
	for _, tt := range tests {
		if _, why := NewPlot(tt.events, tt.dpt); why != tt.want {
			t.Errorf("%s: reason %q, want %q", tt.name, why, tt.want)
		}
	}

	many := make([]Event, MaxChartEvents+1)
	for i := range many {
		many[i] = ev(time.Duration(i)*time.Second, `"20"`, "9.001")
	}
	if _, why := NewPlot(many, "9.001"); why != NoChartTooMany {
		t.Errorf("too many events: %q", why)
	}
	if _, why := NewPlot(many[:MaxChartEvents], "9.001"); why != ChartOK {
		t.Errorf("at the limit: %q", why)
	}
}

func TestDecodeEvent(t *testing.T) {
	if _, err := decodeEvent(resource("e1", "not a time", `1`)); err == nil {
		t.Error("an event without a readable timestamp was accepted")
	}
	got, err := decodeEvent(resource("e1", "2026-12-18T06:00:00.123Z", `"21.5"`))
	if err != nil || got.ID != "e1" || got.GA != "1/2/3" || !got.Time.Equal(time.Date(2026, 12, 18, 6, 0, 0, 123e6, time.UTC)) ||
		string(got.Value) != `"21.5"` || got.ValueType != "number" || got.DPTAtCapture != "9.001" || got.Imported {
		t.Errorf("event = %+v, %v", got, err)
	}

	imported, err := decodeEvent(gateway.Resource{
		ID:         "e2",
		Attributes: json.RawMessage(`{"timestamp":"2026-12-18T06:00:00Z","value":"1","valueType":"string","dptAtCapture":null}`),
		Meta:       json.RawMessage(`{"ga":"1/2/4","imported":true}`),
	})
	if err != nil || !imported.Imported || imported.DPTAtCapture != "" || string(imported.Value) != `"1"` || imported.ValueType != "string" {
		t.Errorf("imported event = %+v, %v", imported, err)
	}
}

// Points whose DPT at capture is not known are drawn, but counted, so the
// page can say that their reading is uncertain (spec 3.6).
func TestPlotCountsUncertainPoints(t *testing.T) {
	events := []Event{
		ev(0, `"1"`, "1.001"),
		{ID: "imported", Time: t0.Add(time.Minute), Value: json.RawMessage(`"0"`), Imported: true},
		{ID: "unknown", Time: t0.Add(2 * time.Minute), Value: json.RawMessage(`"1"`)},
	}
	p, why := NewPlot(events, "1.001")
	if why != ChartOK || len(p.Points) != 3 || p.Uncertain != 2 {
		t.Errorf("plot = %+v, %q; want 3 points, 2 uncertain", p, why)
	}
	if certain, _ := NewPlot(events[:1], "1.001"); certain.Uncertain != 0 {
		t.Errorf("certain plot has %d uncertain points", certain.Uncertain)
	}
}

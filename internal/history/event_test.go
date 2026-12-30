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
		{"relative dimming, stored as text", ev(0, `"{\"increase\":true,\"stepCode\":1}"`, "3.007"), "3.007", "Brighter", false, false},
		{"relative dimming, DPT unknown", ev(0, `"{\"increase\":true,\"stepCode\":1}"`, ""), "3.007", "Brighter", false, true},
		{"relative dimming, raw number of an older event", ev(0, `9`, "3.007"), "3.007", "9", false, false},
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
	got := Analyze(NewSeries(events), "9.001", t0, t0.Add(24*time.Hour)).Summary
	want := Summary{Total: 4, Imported: 1, Unknown: 1, Changed: 1, Null: 1}
	if got != want {
		t.Errorf("summary = %+v, want %+v", got, want)
	}
}

// plotOf draws events over the 24 hours from t0.
func plotOf(events []Event, dpt string) (Plot, NoChart) {
	a := Analyze(NewSeries(events), dpt, t0, t0.Add(24*time.Hour))
	return a.Plot, a.NoChart
}

func TestPlot(t *testing.T) {
	temp := []Event{ev(0, `"20"`, "9.001"), ev(time.Hour, `21.5`, "9.001"), ev(2*time.Hour, `"19"`, "")}
	p, why := plotOf(temp, "9.001")
	if why != ChartOK || p.Kind != datapoints.KindNumeric || len(p.Points) != 3 || p.Min != 19 || p.Max != 21.5 || p.Unit != "°C" {
		t.Errorf("numeric: %+v, %q", p, why)
	}

	sw := []Event{ev(0, `true`, "1.001"), ev(time.Hour, `"0"`, "1.001"), ev(2*time.Hour, `1`, "")}
	p, why = plotOf(sw, "1.001")
	if why != ChartOK || p.Kind != datapoints.KindBinary || p.On != "On" || p.Off != "Off" ||
		p.Points[0].Value != 1 || p.Points[1].Value != 0 || p.Points[2].Value != 1 {
		t.Errorf("binary: %+v, %q", p, why)
	}
	if p, _ = plotOf([]Event{ev(0, `1`, "1.018")}, "1.018"); p.On != "1" || p.Off != "0" {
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
		if _, why := plotOf(tt.events, tt.dpt); why != tt.want {
			t.Errorf("%s: reason %q, want %q", tt.name, why, tt.want)
		}
	}
}

// A longer history is reduced to slices of the range, each with the lowest,
// the highest and the last value; up to the limit every event is a point.
func TestAChartOfManyEventsIsReduced(t *testing.T) {
	many := make([]Event, MaxChartEvents+1)
	for i := range many {
		many[i] = ev(time.Duration(i)*time.Second, `"20"`, "9.001")
	}
	many[100].Value = json.RawMessage(`"25"`)
	many[len(many)-1].Value = json.RawMessage(`"18"`)

	p, why := plotOf(many, "9.001")
	if why != ChartOK || !p.Reduced || p.Points != nil || p.Count != len(many) || p.Min != 18 || p.Max != 25 {
		t.Fatalf("reduced: why %q, reduced %v, points %d, count %d, %v–%v", why, p.Reduced, len(p.Points), p.Count, p.Min, p.Max)
	}
	// The events span 2,001 s of 24 h: they all fall into the first slice
	// (172.8 s each) and the following ones.
	total := 0
	for _, s := range p.Slices {
		total += s.Count
		if s.Min > s.Last || s.Last > s.Max {
			t.Errorf("slice %d: last %v outside %v–%v", s.Index, s.Last, s.Min, s.Max)
		}
	}
	if total != len(many) {
		t.Errorf("slices hold %d events, want %d", total, len(many))
	}
	first := p.Slices[0]
	if first.Index != 0 || first.Max != 25 || first.Min != 20 {
		t.Errorf("first slice = %+v, want the 25 among the 20s", first)
	}
	if last := p.Slices[len(p.Slices)-1]; last.Last != 18 {
		t.Errorf("last slice = %+v, want the final value 18", last)
	}

	if p, why := plotOf(many[:MaxChartEvents], "9.001"); why != ChartOK || p.Reduced || len(p.Points) != MaxChartEvents {
		t.Errorf("at the limit: why %q, reduced %v, points %d", why, p.Reduced, len(p.Points))
	}
}

func TestEventsOutsideTheRangeFallIntoTheOuterSlices(t *testing.T) {
	events := make([]Event, MaxChartEvents+2)
	for i := range events {
		events[i] = ev(24*time.Hour+time.Duration(i)*time.Second, `"20"`, "9.001")
	}
	events[0].Time = t0.Add(-time.Hour)
	p, _ := plotOf(events, "9.001")
	if p.Slices[0].Index != 0 || p.Slices[len(p.Slices)-1].Index != ChartSlices-1 {
		t.Errorf("slices from %d to %d", p.Slices[0].Index, p.Slices[len(p.Slices)-1].Index)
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
	p, why := plotOf(events, "1.001")
	if why != ChartOK || len(p.Points) != 3 || p.Uncertain != 2 {
		t.Errorf("plot = %+v, %q; want 3 points, 2 uncertain", p, why)
	}
	if certain, _ := plotOf(events[:1], "1.001"); certain.Uncertain != 0 {
		t.Errorf("certain plot has %d uncertain points", certain.Uncertain)
	}
}

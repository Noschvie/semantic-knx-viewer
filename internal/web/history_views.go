// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/history"
)

// History is the shared cache of the events of a datapoint per range;
// *history.Service implements it.
type History interface {
	Read(ctx context.Context, q history.Query, force bool) history.Snapshot
}

// historyRows is the events per page of the table.
const historyRows = 100

// The chart is drawn on a 1000 × 100 box that is stretched to its size. The
// two levels sit a little inside, so the labels of the y axis (which are
// centred on the box edges) line up with them.
const (
	chartWidth  = 1000.0
	chartTop    = 6.0
	chartBottom = 94.0
	chartMiddle = 50.0
)

// historyMessage is the text for a failed read of the history; it never holds
// gateway details.
func historyMessage(err error) string {
	switch {
	case errors.Is(err, history.ErrTooMany):
		return fmt.Sprintf("There are more events in this range than the viewer reads (%s). Choose a shorter range.", number(history.MaxEvents))
	case errors.Is(err, history.ErrChanged):
		return "The events changed while they were read."
	}
	return dashboard.Message(err)
}

func historyCanRetry(err error) bool {
	if errors.Is(err, history.ErrTooMany) {
		return false
	}
	return errors.Is(err, history.ErrChanged) || dashboard.CanRetry(err)
}

// HistoryView is the history panel of the detail page: the controls of the
// range, a chart where the DPT allows one, and the table of all events,
// newest first.
type HistoryView struct {
	ID    string
	DPT   string
	Snap  history.Snapshot
	State listState
	Loc   *time.Location
	Now   time.Time
	// Range is what the request asked for. RangeErr says why it cannot be
	// used; nothing is read then.
	Range    history.Range
	RangeErr error
	// ReadErr is why the datapoint could not be read: without it there is
	// no DPT to read the events with.
	ReadErr error
	// Chart is nil without a chart; Snap.NoChart then says why.
	Chart *HistoryChart
	// Page of the table, of Pages; First and Last are the positions of its
	// first and last row among all events, counted from the newest.
	Page, Pages int
	First, Last int
	Rows        []history.Reading
}

// newHistoryView reads the range of the request. The events are added with
// withSnapshot.
func newHistoryView(id string, state listState, loc *time.Location, now time.Time) HistoryView {
	v := HistoryView{ID: id, State: state, Loc: loc, Now: now, Page: 1, Pages: 1}
	v.Range, v.RangeErr = history.ParseRange(loc, state.Range, state.From, state.To)
	return v
}

// withSnapshot adds the events of the datapoint; the page of the event table
// is kept in the state, so a reload stays on it. Until events are there
// (loading, failed) the requested page is kept as it is, not reset to 1.
func (v HistoryView) withSnapshot(dp datapoints.Datapoint, snap history.Snapshot) HistoryView {
	v.DPT, v.Snap = dp.DPT, snap
	n := snap.Events.Len()
	if n == 0 {
		return v
	}
	if snap.NoChart == history.ChartOK {
		chart := newHistoryChart(snap.Plot, dp.DPT, v.Phrase(), snap, v.Loc)
		v.Chart = &chart
	}

	v.Pages = (n + historyRows - 1) / historyRows
	v.Page = min(max(v.State.Events, 1), v.Pages)
	v.State.Events = v.Page
	first := (v.Page - 1) * historyRows
	last := min(first+historyRows, n)
	v.First, v.Last = first+1, last
	for pos := first; pos < last; pos++ {
		v.Rows = append(v.Rows, history.Read(snap.Events.At(n-1-pos), dp.DPT))
	}
	return v
}

// Phrase names the range in a sentence.
func (v HistoryView) Phrase() string {
	switch v.Range.Preset {
	case history.Last7Days:
		return "the last 7 days"
	case history.LastMonth:
		return "the last month"
	case history.Custom:
		return "the chosen range"
	}
	return "the last 24 hours"
}

// Eyebrow is the small title above the heading of the panel.
func (v HistoryView) Eyebrow() string {
	if v.RangeErr != nil {
		return "Range"
	}
	return v.Range.Label()
}

// PresetLink is a link to one of the ready-made ranges.
type PresetLink struct {
	Label, Href string
	Current     bool
}

// Presets are the links to the ranges of 24 hours, 7 days and one month; the
// one that is shown is marked.
func (v HistoryView) Presets() []PresetLink {
	var links []PresetLink
	for _, p := range []struct {
		preset history.Preset
		label  string
	}{{history.Last24Hours, "24 hours"}, {history.Last7Days, "7 days"}, {history.LastMonth, "1 month"}} {
		links = append(links, PresetLink{
			Label:   p.label,
			Href:    v.State.withPreset(v.path(), p.preset) + "#history",
			Current: v.RangeErr == nil && v.Range.Preset == p.preset,
		})
	}
	return links
}

func (v HistoryView) path() string { return "/datapoints/" + url.PathEscape(v.ID) }

// FormPath is where the form of the custom range goes; the list state stays
// in hidden fields.
func (v HistoryView) FormPath() string { return v.path() + "#history" }

// Custom reports that the range is the one typed into the form.
func (v HistoryView) Custom() bool { return v.State.Range == string(history.Custom) }

// ZoneNote tells in which time zone the times of the form are read.
func (v HistoryView) ZoneNote() string {
	return fmt.Sprintf("Times are in %s. A range may be one calendar month at most.", zoneLabel(v.Loc, v.Now))
}

// FragmentPath is where app.js reloads the live part of the history from.
func (v HistoryView) FragmentPath() string {
	return v.State.withEvents("/fragments/datapoints/"+url.PathEscape(v.ID)+"/history", v.State.Events)
}

// Unreadable reports that there are no events to ask for yet because the
// datapoint could not be read.
func (v HistoryView) Unreadable() bool { return v.RangeErr == nil && v.ReadErr != nil }

// Failed reports that there is no history at all because the read failed.
func (v HistoryView) Failed() bool {
	return !v.Snap.Pending && v.Snap.Events.Len() == 0 && !v.Snap.Complete && v.Snap.Err != nil
}

// Partial reports that only a part of the events was read.
func (v HistoryView) Partial() bool {
	return !v.Snap.Pending && !v.Snap.Complete && v.Snap.Events.Len() > 0
}

// Outdated reports that the history is a complete older one that could not
// be refreshed.
func (v HistoryView) Outdated() bool { return v.Snap.Complete && v.Snap.Err != nil }

// Empty reports that the gateway had no events in the range; only a complete
// read can say so.
func (v HistoryView) Empty() bool { return v.Snap.Complete && v.Snap.Events.Len() == 0 }

// Waiting reports that the live part should ask again soon: a read runs.
func (v HistoryView) Waiting() bool { return v.Snap.Pending || v.Snap.Scanning }

// Problem is what the panel shows when there is no history.
func (v HistoryView) Problem() metricState {
	return metricState{Key: "history", Message: v.Message(), CanRetry: v.CanRetry()}
}

func (v HistoryView) Message() string { return historyMessage(v.Snap.Err) }

// CanRetry reports whether a retry can help after the failure.
func (v HistoryView) CanRetry() bool { return historyCanRetry(v.Snap.Err) }

// Progress says how far the read is.
func (v HistoryView) Progress() string {
	if v.Snap.Queued {
		return "Waiting for other history reads to finish."
	}
	if v.Snap.Loaded == 0 {
		return "Waiting for the gateway."
	}
	return fmt.Sprintf("Loaded %s so far.", plural(v.Snap.Loaded, "event"))
}

// IncompleteText says how much was read.
func (v HistoryView) IncompleteText() string {
	text := v.Message() + " "
	if errors.Is(v.Snap.Err, history.ErrTooMany) {
		return text + fmt.Sprintf("These are the oldest %s of the range.", plural(v.Snap.Events.Len(), "event"))
	}
	return text + fmt.Sprintf("Only %s could be read.", plural(v.Snap.Events.Len(), "event"))
}

// Period is the period the events were requested for.
func (v HistoryView) Period() string {
	return dateTimeZone(v.Loc, v.Snap.Start) + " to " + dateTimeZone(v.Loc, v.Snap.End)
}

// CountText is the count above the table.
func (v HistoryView) CountText() string {
	text := fmt.Sprintf("Showing %s–%s of %s, newest first", number(v.First), number(v.Last), plural(v.Snap.Events.Len(), "event"))
	if !v.Snap.Complete {
		text += " read so far"
	}
	return text
}

// PagePath is the detail page at a page of the table, at the history panel.
func (v HistoryView) PagePath(page int) string {
	return v.State.withEvents(v.path(), page) + "#history"
}

// Notes are the things a reader of the values has to know (spec 3.6).
func (v HistoryView) Notes() []string {
	var notes []string
	s := v.Snap.Summary
	if s.Imported > 0 {
		notes = append(notes, fmt.Sprintf("%s imported from knx-lens. Their DPT at capture is not known, so the table shows their values as sent.", eventsAre(s.Imported, "was", "were")))
	}
	if s.Unknown > 0 {
		notes = append(notes, fmt.Sprintf("%s no DPT at capture. Reading the values with the current DPT %s may not be right.", eventsAre(s.Unknown, "has", "have"), v.DPT))
	}
	if s.Changed > 0 {
		notes = append(notes, fmt.Sprintf("%s captured under another DPT than the current one (%s). They are shown as received.", eventsAre(s.Changed, "was", "were"), v.DPT))
	}
	if s.Null > 0 {
		notes = append(notes, fmt.Sprintf("%s no value.", eventsAre(s.Null, "has", "have")))
	}
	return notes
}

// eventsAre is "1 event was" or "3 events were".
func eventsAre(n int, one, many string) string {
	if n == 1 {
		return "1 event " + one
	}
	return number(n) + " events " + many
}

// Tick is a label of the x axis: the date is only given for ranges of more
// than a day and a half.
type Tick struct{ Date, Time string }

// HistoryChart is a step chart as SVG paths. It needs no script and no size
// from the server.
type HistoryChart struct {
	// Line holds each value until the next event; Dots marks the events.
	// Bars are the extremes of the slices of a reduced chart.
	Line, Dots, Bars string
	// Top and Bottom label the y axis. Flat is a numeric series of one value:
	// only Top is shown, in the middle.
	Top, Bottom string
	Flat        bool
	// Ticks are the times at 0, ⅓, ⅔ and the whole range; Tall when they
	// have a date.
	Ticks   [4]Tick
	Tall    bool
	Summary string
	// Reduced says that the chart draws time slices instead of events, and
	// how; "" for a chart of every event.
	Reduced string
	// Uncertain says that some points are read with the current DPT although
	// their DPT at capture is not known; "" if every point is certain.
	Uncertain string
}

func newHistoryChart(p history.Plot, dpt, phrase string, snap history.Snapshot, loc *time.Location) HistoryChart {
	span := float64(snap.End.Sub(snap.Start))
	x := func(t time.Time) float64 {
		if span <= 0 {
			return 0
		}
		return min(max(float64(t.Sub(snap.Start))/span, 0), 1) * chartWidth
	}
	flat := p.Kind == datapoints.KindNumeric && p.Max == p.Min
	y := func(v float64) float64 {
		switch {
		case p.Kind == datapoints.KindBinary && v >= 1:
			return chartTop
		case p.Kind == datapoints.KindBinary:
			return chartBottom
		case flat:
			return chartMiddle
		}
		return chartBottom - (v-p.Min)/(p.Max-p.Min)*(chartBottom-chartTop)
	}

	var line, dots, bars strings.Builder
	step := func(i int, px, py string) {
		if i == 0 {
			line.WriteString("M" + px + " " + py)
		} else {
			line.WriteString("H" + px + "V" + py)
		}
		dots.WriteString("M" + px + " " + py + "h.1")
	}
	if p.Reduced {
		for i, s := range p.Slices {
			px := coord((float64(s.Index) + 0.5) * chartWidth / history.ChartSlices)
			step(i, px, coord(y(s.Last)))
			if s.Min != s.Max {
				bars.WriteString("M" + px + " " + coord(y(s.Max)) + "V" + coord(y(s.Min)))
			}
		}
	} else {
		for i, pt := range p.Points {
			step(i, coord(x(pt.Time)), coord(y(pt.Value)))
		}
	}

	c := HistoryChart{Line: line.String(), Dots: dots.String(), Bars: bars.String(), Flat: flat}
	if p.Kind == datapoints.KindBinary {
		c.Top, c.Bottom = p.On, p.Off
	} else {
		c.Top, c.Bottom = axisValue(p.Max, p.Unit), axisValue(p.Min, p.Unit)
	}
	c.Ticks, c.Tall = ticks(snap.Start, snap.End, loc)
	what := fmt.Sprintf("values from %s to %s", c.Bottom, c.Top)
	if p.Kind == datapoints.KindBinary {
		what = fmt.Sprintf("switching between %s and %s", p.Off, p.On)
	} else if flat {
		what = "always " + c.Top
	}
	c.Summary = fmt.Sprintf("Chart of %s over %s, %s.", plural(p.Count, "event"), phrase, what)
	if p.Reduced {
		c.Reduced = fmt.Sprintf("Reduced: the %s are drawn as up to %s time slices. A bar spans the lowest to the highest value of a slice; the dot and the line follow its latest value. The table lists every event.",
			plural(p.Count, "event"), number(history.ChartSlices))
		c.Summary += " Reduced to time slices."
	}
	if p.Uncertain > 0 {
		c.Uncertain = fmt.Sprintf("The chart reads %s with the current DPT %s although their DPT at capture is not known, so this reading is uncertain.",
			plural(p.Uncertain, "event"), dpt)
		c.Summary += " The reading of some events is uncertain."
	}
	return c
}

// ticks are the times of the x axis at 0, ⅓, ⅔ and the end of the range, in
// loc: with seconds for a range of minutes, the time of day up to a day and a
// half, and the date above it.
func ticks(start, end time.Time, loc *time.Location) (t [4]Tick, tall bool) {
	span := end.Sub(start)
	for i := range t {
		at := start.Add(span * time.Duration(i) / 3).In(loc)
		switch {
		case span < 10*time.Minute:
			t[i].Time = at.Format("15:04:05")
		case span <= 36*time.Hour:
			t[i].Time = at.Format("15:04")
		default:
			t[i].Date, t[i].Time = at.Format("2 Jan"), at.Format("15:04")
			tall = true
		}
	}
	return t, tall
}

func coord(f float64) string { return strconv.FormatFloat(f, 'f', 1, 64) }

// axisValue is a number of the y axis with its unit.
func axisValue(v float64, unit string) string {
	text := strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64)
	if unit != "" {
		text += " " + unit
	}
	return text
}

// timeMillis is a time of an event with milliseconds and the time zone.
func timeMillis(loc *time.Location, t time.Time) string {
	return t.In(loc).Format("2 Jan 2006, 15:04:05.000 MST")
}

func isoMillis(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

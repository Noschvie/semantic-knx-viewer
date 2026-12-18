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

// History is the shared cache of the last 24 hours of a datapoint;
// *history.Service implements it.
type History interface {
	Recent(ctx context.Context, id string, force bool) history.Snapshot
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
		return fmt.Sprintf("There are more events in this range than the viewer reads (%s).", number(history.MaxEvents))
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

// HistoryView is the history panel of the detail page: a chart where the DPT
// allows one, and the table of all events, newest first.
type HistoryView struct {
	ID    string
	DPT   string
	Snap  history.Snapshot
	State listState
	Loc   *time.Location
	// Summary counts what a reader has to be told about the values.
	Summary history.Summary
	// Chart is nil without a chart; NoChart then says why.
	Chart   *HistoryChart
	NoChart history.NoChart
	// Page of the table, of Pages; First and Last are the positions of its
	// first and last row among all events, counted from the newest.
	Page, Pages int
	First, Last int
	Rows        []history.Reading
}

func newHistoryView(id string, dp datapoints.Datapoint, snap history.Snapshot, state listState, loc *time.Location) HistoryView {
	v := HistoryView{ID: id, DPT: dp.DPT, Snap: snap, State: state, Loc: loc, Page: 1, Pages: 1}
	events := snap.Events
	if len(events) == 0 {
		return v
	}
	v.Summary = history.Summarize(events, dp.DPT)
	if plot, why := history.NewPlot(events, dp.DPT); why == history.ChartOK {
		chart := newHistoryChart(plot, dp.DPT, snap, loc)
		v.Chart = &chart
	} else {
		v.NoChart = why
	}

	n := len(events)
	v.Pages = (n + historyRows - 1) / historyRows
	v.Page = min(max(state.Events, 1), v.Pages)
	first := (v.Page - 1) * historyRows
	last := min(first+historyRows, n)
	v.First, v.Last = first+1, last
	for pos := first; pos < last; pos++ {
		v.Rows = append(v.Rows, history.Read(events[n-1-pos], dp.DPT))
	}
	return v
}

// Failed reports that there is no history at all because the read failed.
func (v HistoryView) Failed() bool {
	return !v.Snap.Pending && len(v.Snap.Events) == 0 && !v.Snap.Complete && v.Snap.Err != nil
}

// Partial reports that only a part of the events was read.
func (v HistoryView) Partial() bool {
	return !v.Snap.Pending && !v.Snap.Complete && len(v.Snap.Events) > 0
}

// Outdated reports that the history is a complete older one that could not
// be refreshed.
func (v HistoryView) Outdated() bool { return v.Snap.Complete && v.Snap.Err != nil }

// Empty reports that the gateway had no events in the range; only a complete
// read can say so.
func (v HistoryView) Empty() bool { return v.Snap.Complete && len(v.Snap.Events) == 0 }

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
	if v.Snap.Loaded == 0 {
		return "Waiting for the gateway."
	}
	return fmt.Sprintf("Loaded %s so far.", plural(v.Snap.Loaded, "event"))
}

// IncompleteText says how much was read.
func (v HistoryView) IncompleteText() string {
	text := v.Message() + " "
	if errors.Is(v.Snap.Err, history.ErrTooMany) {
		return text + fmt.Sprintf("These are the oldest %s of the range.", plural(len(v.Snap.Events), "event"))
	}
	return text + fmt.Sprintf("Only %s could be read.", plural(len(v.Snap.Events), "event"))
}

// Range is the period the events were requested for.
func (v HistoryView) Range() string {
	return dateTimeZone(v.Loc, v.Snap.Start) + " to " + dateTimeZone(v.Loc, v.Snap.End)
}

// CountText is the count above the table.
func (v HistoryView) CountText() string {
	text := fmt.Sprintf("Showing %s–%s of %s, newest first", number(v.First), number(v.Last), plural(len(v.Snap.Events), "event"))
	if !v.Snap.Complete {
		text += " read so far"
	}
	return text
}

// PagePath is the detail page at a page of the table, at the history panel.
func (v HistoryView) PagePath(page int) string {
	return v.State.withEvents("/datapoints/"+url.PathEscape(v.ID), page) + "#history"
}

// Notes are the things a reader of the values has to know (spec 3.6).
func (v HistoryView) Notes() []string {
	var notes []string
	s := v.Summary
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

// HistoryChart is a step chart as SVG paths. It needs no script and no size
// from the server.
type HistoryChart struct {
	// Line holds each value until the next event; Dots marks the events.
	Line, Dots string
	// Top and Bottom label the y axis. Flat is a numeric series of one value:
	// only Top is shown, in the middle.
	Top, Bottom string
	Flat        bool
	// Ticks are the times at 0, 8, 16 and 24 hours of the range.
	Ticks   [4]string
	Summary string
	// Uncertain says that some points are read with the current DPT although
	// their DPT at capture is not known; "" if every point is certain.
	Uncertain string
}

func newHistoryChart(p history.Plot, dpt string, snap history.Snapshot, loc *time.Location) HistoryChart {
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

	var line, dots strings.Builder
	for i, pt := range p.Points {
		px, py := coord(x(pt.Time)), coord(y(pt.Value))
		if i == 0 {
			line.WriteString("M" + px + " " + py)
		} else {
			line.WriteString("H" + px + "V" + py)
		}
		dots.WriteString("M" + px + " " + py + "h.1")
	}

	c := HistoryChart{Line: line.String(), Dots: dots.String(), Flat: flat}
	if p.Kind == datapoints.KindBinary {
		c.Top, c.Bottom = p.On, p.Off
	} else {
		c.Top, c.Bottom = axisValue(p.Max, p.Unit), axisValue(p.Min, p.Unit)
	}
	for i := range c.Ticks {
		c.Ticks[i] = snap.Start.Add(time.Duration(i) * history.Window / 3).In(loc).Format("15:04")
	}
	what := fmt.Sprintf("values from %s to %s", c.Bottom, c.Top)
	if p.Kind == datapoints.KindBinary {
		what = fmt.Sprintf("switching between %s and %s", p.Off, p.On)
	} else if flat {
		what = "always " + c.Top
	}
	c.Summary = fmt.Sprintf("Chart of %s over the last 24 hours, %s.", plural(len(p.Points), "event"), what)
	if p.Uncertain > 0 {
		c.Uncertain = fmt.Sprintf("The chart reads %s with the current DPT %s although their DPT at capture is not known, so this reading is uncertain. The table shows them as sent.",
			plural(p.Uncertain, "event"), dpt)
		c.Summary += " The reading of some events is uncertain."
	}
	return c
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

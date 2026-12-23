// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/live"
)

// LiveView is the content of the Live page as it opens: always empty (spec
// 3.11). app.js fills it from the stream.
type LiveView struct {
	// Query is the search of the URL; the DPT selection is read by app.js.
	Query string
	// Configured is false without a gateway; there is no stream then.
	Configured bool
}

// The messages of the stream. All texts and times are formatted here, in TZ;
// app.js only places them, as text, never as HTML.

type livePing struct {
	// Now is the time of the viewer in Unix milliseconds, so the page can
	// name the begin of an interruption whatever its own clock says.
	Now int64 `json:"now"`
}

type liveState struct {
	// Kind is "connecting", "live", "reconnecting" or "unavailable".
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Reason string `json:"reason,omitempty"`
	// Lost is when the changes stopped arriving, in Unix milliseconds. A page
	// whose stream ends before the connection is back names it as "since".
	Lost int64 `json:"lost,omitempty"`
}

type liveMarker struct {
	Text string `json:"text"`
}

type liveDPT struct {
	DPT   string `json:"dpt"`
	Count int    `json:"count"`
}

type liveChange struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	// Note says why there is no name.
	Note string `json:"note,omitempty"`
	Href string `json:"href,omitempty"`
	GA   string `json:"ga,omitempty"`
	DPT  string `json:"dpt,omitempty"`
	// Value is empty for an event without a usable value.
	Value string `json:"value,omitempty"`
	// Flag explains a value that is shown as received although its DPT is known.
	Flag string `json:"flag,omitempty"`
	// Time is shown, Full is its title, ISO the machine-readable one.
	Time string `json:"time"`
	Full string `json:"full"`
	ISO  string `json:"iso"`
}

func newLiveState(st live.State, loc *time.Location) liveState {
	out := liveState{Kind: "connecting", Text: "Connecting", Reason: st.Reason}
	if !st.LostAt.IsZero() {
		out.Lost = st.LostAt.UnixMilli()
	}
	switch st.Kind {
	case live.StateConnected:
		out.Kind, out.Text = "live", "Live since "+clockTime(loc, st.Since)
	case live.StateReconnecting:
		out.Kind, out.Text = "reconnecting", "Reconnecting"
	case live.StateUnavailable:
		out.Kind, out.Text = "unavailable", "Live updates not available"
	}
	return out
}

func newLiveGap(from, to time.Time, loc *time.Location) liveMarker {
	start, end := clockTime(loc, from), clockTime(loc, to)
	if !sameDay(from, to, loc) {
		start, end = dateTimeZone(loc, from), dateTimeZone(loc, to)
	}
	return liveMarker{Text: "Connection interrupted from " + start + " to " + end + "; changes in between are not shown."}
}

func sameDay(a, b time.Time, loc *time.Location) bool {
	return a.In(loc).Format(time.DateOnly) == b.In(loc).Format(time.DateOnly)
}

// newLiveChange is the row of a value change. dp is the datapoint of the list
// if known; complete says whether the list can be trusted to know them all.
func newLiveChange(item live.Item, dp datapoints.Datapoint, known, complete bool, loc *time.Location, now time.Time) liveChange {
	e := item.Event
	at := e.Timestamp
	if at.IsZero() {
		at = item.Received
	}
	c := liveChange{ID: e.ID, GA: e.GA, DPT: e.DPT, Full: timeMillis(loc, at), ISO: isoMillis(at)}
	c.Time = at.In(loc).Format("15:04:05.000")
	if !sameDay(at, now, loc) {
		c.Time = c.Full
	}

	// Interpreted only when the event names its DPT and the datapoint still
	// has it; otherwise as received (spec 3.4).
	dpt, capture := e.DPT, e.DPT
	if known {
		c.Name = shorten(dp.Name(), 200)
		if c.GA == "" {
			c.GA = dp.GA
		}
		if e.DPT != "" && dp.DPT != "" {
			dpt = dp.DPT
		}
	} else if complete {
		c.Note = "Not in the datapoint list"
	} else {
		c.Note = "Name not available yet"
	}
	if e.HasValue() {
		value := datapoints.DisplayValue(e.Value, e.ValueType, dpt, capture)
		c.Value, c.Flag = shorten(value.Text, 80), value.Note
	}
	return c
}

// liveNames resolves the resource IDs of a stream in the datapoint list.
type liveNames struct {
	asked time.Time
	snap  datapoints.Snapshot
	byID  map[string]int
}

// refresh reads the datapoint list again unless that was done within minAge.
// It waits only while there is no list at all, and not for long.
func (n *liveNames) refresh(ctx context.Context, catalog Catalog, minAge time.Duration) {
	if !n.asked.IsZero() && time.Since(n.asked) < minAge {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, pageWait)
	defer cancel()
	snap := catalog.Snapshot(ctx, false)
	n.asked = time.Now()
	if n.byID != nil && snap.Fetched.Equal(n.snap.Fetched) && len(snap.Items) == len(n.snap.Items) {
		n.snap = snap
		return
	}
	n.snap, n.byID = snap, make(map[string]int, len(snap.Items))
	for i, dp := range snap.Items {
		n.byID[dp.ID] = i
	}
}

func (n *liveNames) known() bool    { return len(n.snap.Items) > 0 }
func (n *liveNames) complete() bool { return n.snap.Complete }

func (n *liveNames) lookup(id string) (datapoints.Datapoint, bool) {
	i, ok := n.byID[id]
	if !ok {
		return datapoints.Datapoint{}, false
	}
	return n.snap.Items[i], true
}

// dpts lists the DPTs of the datapoint list with their number of datapoints,
// by number: 1.001, 5.001, 14.019.
func (n *liveNames) dpts() []liveDPT {
	counts := map[string]int{}
	for _, dp := range n.snap.Items {
		if dp.DPT != "" {
			counts[dp.DPT]++
		}
	}
	list := make([]liveDPT, 0, len(counts))
	for dpt, count := range counts {
		list = append(list, liveDPT{DPT: dpt, Count: count})
	}
	slices.SortFunc(list, func(a, b liveDPT) int {
		aMain, aSub := dptNumbers(a.DPT)
		bMain, bSub := dptNumbers(b.DPT)
		return cmp.Or(cmp.Compare(aMain, bMain), cmp.Compare(aSub, bSub), strings.Compare(a.DPT, b.DPT))
	})
	return list
}

// dptNumbers splits "9.001" into 9 and 1; anything else sorts last.
func dptNumbers(dpt string) (main, sub int) {
	m, s, _ := strings.Cut(dpt, ".")
	main, err := strconv.Atoi(m)
	if err != nil {
		return 1 << 30, 0
	}
	sub, _ = strconv.Atoi(s)
	return main, sub
}

// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

// Dashboard is the shared cache of gateway statistics and health that
// Overview, Service and the status bar read; *dashboard.Service implements it.
type Dashboard interface {
	Overview(ctx context.Context, force bool) dashboard.Overview
	Status(ctx context.Context, force bool) dashboard.Status
}

// StatusView is the content of the status bar.
type StatusView struct {
	Status   dashboard.Status
	TimeZone string
}

// GatewayText is the overall status as text; the colour only adds to it.
func (v StatusView) GatewayText() string { return v.Status.Level.String() }

// GatewayClass is the CSS class of the indicator dot of the overall status.
func (v StatusView) GatewayClass() string { return levelClass(v.Status.Level) }

// Database is the database check, which the gateway reports.
func (v StatusView) Database() dashboard.Check { return v.Status.Check("database") }

func levelClass(level dashboard.Level) string {
	switch level {
	case dashboard.LevelHealthy:
		return "ok"
	case dashboard.LevelDegraded:
		return "degraded"
	case dashboard.LevelDown:
		return "fail"
	}
	return "unknown"
}

func stateClass(state dashboard.State) string {
	switch state {
	case dashboard.StateOK:
		return "ok"
	case dashboard.StateWarn:
		return "degraded"
	case dashboard.StateError:
		return "fail"
	}
	return "unknown"
}

// metricState is what a tile or panel shows instead of a value.
type metricState struct {
	// Key tells the Retry buttons apart, so the focus returns to the one
	// that was pressed.
	Key      string
	Pending  bool
	Message  string
	CanRetry bool
	// LastOK is when the last good value was read; zero if never.
	LastOK time.Time
}

func stateOf[T any](key string, m dashboard.Metric[T]) metricState {
	return metricState{
		Key:      key,
		Pending:  m.Pending,
		Message:  dashboard.Message(m.Err),
		CanRetry: dashboard.CanRetry(m.Err),
		LastOK:   m.LastOK,
	}
}

// OverviewView is the content of the Overview page.
type OverviewView struct {
	O      dashboard.Overview
	Loc    *time.Location
	Hourly ChartView
	Daily  ChartView
}

func newOverviewView(o dashboard.Overview, loc *time.Location) OverviewView {
	v := OverviewView{O: o, Loc: loc}
	if o.Hourly.OK() {
		v.Hourly = newChartView("hourly", hourlyKind, o.Hourly.Value, loc)
	}
	if o.Daily.OK() {
		v.Daily = newChartView("daily", dailyKind, o.Daily.Value, loc)
	}
	return v
}

// Pending reports whether any part still waits for its first retrieval, so
// the page asks again after a moment instead of after the poll interval.
func (v OverviewView) Pending() bool {
	o := v.O
	return o.Status.Pending || o.Status.Stats.Pending || o.Events24.Pending || o.Hourly.Pending ||
		o.Daily.Pending || o.Top.Pending
}

// GatewayNote explains the overall status in one line.
func (v OverviewView) GatewayNote() string { return statusNote(v.O.Status) }

// statusNote is the api finding if the gateway is not reached, else the list
// of checks that are not OK.
func statusNote(st dashboard.Status) string {
	if api := st.Check("api"); api.State != dashboard.StateOK {
		return api.Detail
	}
	var problems []string
	for _, check := range st.Checks {
		if check.State != dashboard.StateOK {
			problems = append(problems, check.Name+": "+strings.ToLower(check.State.Label()))
		}
	}
	switch {
	case len(problems) == 0:
		return "All checks are OK."
	case len(problems) > 3:
		return strings.Join(problems[:3], "; ") + fmt.Sprintf("; %d more", len(problems)-3)
	}
	return strings.Join(problems, "; ")
}

// ServiceView is the content of the Service page.
type ServiceView struct {
	Status dashboard.Status
	Loc    *time.Location
}

// Pending reports whether the first retrieval is still running.
func (v ServiceView) Pending() bool { return v.Status.Pending || v.Status.Stats.Pending }

// StatusLabel is the text of the overall status.
func (v ServiceView) StatusLabel() string { return v.Status.Level.String() }

// StatusNote explains the overall status in one line.
func (v ServiceView) StatusNote() string { return statusNote(v.Status) }

// Fact is one line of the general information on the Service page.
type Fact struct{ Label, Value string }

// Facts lists the general information as far as the gateway delivered it.
func (v ServiceView) Facts() []Fact {
	facts := []Fact{}
	version := v.Status.Version
	if version == "" {
		version = "not reported"
	}
	facts = append(facts, Fact{"Gateway version", version})
	if !v.Status.Stats.OK() {
		return facts
	}
	st := v.Status.Stats.Value
	oldest, newest := "no event stored", "no event stored"
	if !st.FirstEvent.IsZero() {
		oldest = dateTime(v.Loc, st.FirstEvent)
	}
	if !st.LastEvent.IsZero() {
		newest = dateTime(v.Loc, st.LastEvent)
	}
	size := st.DatabaseSize
	if size == "" {
		size = "not reported"
	}
	return append(facts,
		Fact{"Oldest event", oldest},
		Fact{"Most recent event", newest},
		Fact{"Datapoints", number(st.DatapointMappings)},
		Fact{"Datapoints with a state", number(st.States)},
		Fact{"Events stored", number(st.Events)},
		Fact{"Database size", size},
	)
}

// Formatting. All times are shown in the configured time zone (D6).

func clockTime(loc *time.Location, t time.Time) string { return t.In(loc).Format("15:04:05") }

func dateTime(loc *time.Location, t time.Time) string { return t.In(loc).Format("2 Jan 2006, 15:04") }

func isoTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// number groups thousands: 12345 becomes "12,345".
func number(n int) string {
	digits := strconv.Itoa(n)
	sign := ""
	if n < 0 {
		sign, digits = "-", digits[1:]
	}
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return sign + digits
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return number(n) + " " + noun + "s"
}

// datapointURL is the detail page of a datapoint by its public resource ID.
func datapointURL(ctx context.Context, id string) templ.SafeURL {
	return appURL(ctx, "/datapoints/"+url.PathEscape(id))
}

// topName is the name of a datapoint, the group address if it has none.
func topName(dp gateway.TopDatapoint) string {
	if dp.Name != "" {
		return dp.Name
	}
	return dp.GA
}

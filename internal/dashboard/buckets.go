// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboard

import (
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

const (
	// HourlyBars is the number of hour buckets of the 24-hour chart.
	HourlyBars = 24
	// DailyBars is today and the 30 days before it.
	DailyBars = 31
)

// Bar is one bucket of a chart.
type Bar struct {
	Start time.Time
	End   time.Time
	Count int
	// Partial marks the bucket that is still running (the current hour or day).
	Partial bool
	// NoData marks a bucket before the oldest stored event: not a zero, but
	// no knowledge (K12).
	NoData bool
}

// Chart is a series of bars, oldest first.
type Chart struct {
	Bars []Bar
	// Max is the largest count of a bar with data, at least 0.
	Max   int
	Total int
	// Approximate is set when day boundaries cannot be exact from whole-hour
	// buckets, i.e. the time zone has an offset that is not a whole hour.
	Approximate bool
}

// hourlyChart builds the 24 buckets that end with the current, partial hour.
// The frame is the gateway's clock at the time of the request, so the chart
// is consistent with the data even when the viewer's clock differs. An hour
// the gateway did not list had no events: a true zero (spec 4.1).
func hourlyChart(es *gateway.EventStats) Chart {
	until := es.Until().UTC()
	current := until.Truncate(time.Hour)
	counts := make(map[time.Time]int, len(es.Hourly))
	for _, b := range es.Hourly {
		counts[b.Hour] = b.Count
	}
	chart := Chart{Bars: make([]Bar, HourlyBars)}
	for i := range chart.Bars {
		start := current.Add(time.Duration(i-(HourlyBars-1)) * time.Hour)
		bar := Bar{Start: start, End: start.Add(time.Hour), Count: counts[start], Partial: i == HourlyBars-1}
		chart.Bars[i] = bar
		chart.Total += bar.Count
		chart.Max = max(chart.Max, bar.Count)
	}
	return chart
}

// dailyStart is the start of the local day n days before the day of t.
// time.Date resolves the local midnight, so a day is 23 or 25 hours long
// where the clocks change (K14).
func dailyStart(t time.Time, loc *time.Location, n int) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d-n, 0, 0, 0, 0, loc)
}

// dailyFetchHours is how many hours back stats/events must look to cover the
// start of the oldest day, plus one so the oldest hour is complete. now is the
// viewer's clock, but the bars follow the gateway's (dailyChart): one more day
// keeps the oldest day complete when the two clocks disagree around
// midnight. Buckets outside the bars are ignored.
func dailyFetchHours(now time.Time, loc *time.Location) int {
	back := now.Sub(dailyStart(now, loc, DailyBars-1))
	hours := int((back + time.Hour - 1) / time.Hour)
	return min(hours+1+clockMarginHours, gateway.MaxEventHours)
}

// clockMarginHours is the extra day dailyFetchHours asks for.
const clockMarginHours = 24

// dailyChart sums the hour buckets per local calendar day. A bucket counts
// for the day in which its first instant lies; with whole-hour offsets that is
// exact. first is the oldest stored event; days that end before it, or all
// days if there is none, have no data.
func dailyChart(es *gateway.EventStats, first time.Time, loc *time.Location) Chart {
	until := es.Until()
	chart := Chart{Bars: make([]Bar, DailyBars)}
	index := make(map[string]int, DailyBars)
	for i := range chart.Bars {
		start := dailyStart(until, loc, DailyBars-1-i)
		end := dailyStart(start.AddDate(0, 0, 1), loc, 0)
		chart.Bars[i] = Bar{
			Start:   start,
			End:     end,
			Partial: end.After(until),
			NoData:  first.IsZero() || !end.After(first),
		}
		index[start.Format(time.DateOnly)] = i
		if _, offset := start.Zone(); offset%3600 != 0 {
			chart.Approximate = true
		}
	}
	for _, b := range es.Hourly {
		if i, ok := index[b.Hour.In(loc).Format(time.DateOnly)]; ok && !chart.Bars[i].NoData {
			chart.Bars[i].Count += b.Count
		}
	}
	for _, bar := range chart.Bars {
		if !bar.NoData {
			chart.Total += bar.Count
			chart.Max = max(chart.Max, bar.Count)
		}
	}
	return chart
}

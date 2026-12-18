// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package dashboard

import (
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
)

func mustLoad(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func utc(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.UTC()
}

// eventsAt builds the gateway's answer for the given clock: one event in each
// listed UTC hour, so a day's count equals the number of its hours listed.
func eventsAt(now time.Time, hours int, buckets ...gateway.HourBucket) *gateway.EventStats {
	total := 0
	for _, b := range buckets {
		total += b.Count
	}
	return &gateway.EventStats{Since: now.Add(-time.Duration(hours) * time.Hour), Hours: hours, TotalEvents: total, Hourly: buckets}
}

func TestHourlyChartHas24BucketsEndingWithThePartialHour(t *testing.T) {
	now := utc(t, "2026-06-15T10:30:00Z")
	es := eventsAt(now, 24,
		gateway.HourBucket{Hour: utc(t, "2026-06-15T10:00:00Z"), Count: 7},
		gateway.HourBucket{Hour: utc(t, "2026-06-15T08:00:00Z"), Count: 3},
		gateway.HourBucket{Hour: utc(t, "2026-06-14T11:00:00Z"), Count: 2},
		gateway.HourBucket{Hour: utc(t, "2026-06-14T10:00:00Z"), Count: 99}, // the partial hour of the period start
	)
	chart := hourlyChart(es)
	if len(chart.Bars) != HourlyBars {
		t.Fatalf("%d bars", len(chart.Bars))
	}
	first, last := chart.Bars[0], chart.Bars[HourlyBars-1]
	if !first.Start.Equal(utc(t, "2026-06-14T11:00:00Z")) || first.Count != 2 || first.Partial {
		t.Errorf("first = %+v", first)
	}
	if !last.Start.Equal(utc(t, "2026-06-15T10:00:00Z")) || last.Count != 7 || !last.Partial {
		t.Errorf("last = %+v", last)
	}
	for i, bar := range chart.Bars[:HourlyBars-1] {
		if bar.Partial || bar.NoData {
			t.Errorf("bar %d = %+v", i, bar)
		}
	}
	if chart.Bars[HourlyBars-3].Count != 3 || chart.Bars[HourlyBars-2].Count != 0 {
		t.Error("an hour without an entry must be a true zero")
	}
	if chart.Total != 12 || chart.Max != 7 {
		t.Errorf("total %d, max %d", chart.Total, chart.Max)
	}
}

func TestDailyChartAcrossDaylightSavingTime(t *testing.T) {
	vienna := mustLoad(t, "Europe/Vienna")
	// 2026-03-29 has 23 hours in Vienna, 2026-10-25 has 25.
	tests := []struct {
		name     string
		now      string
		dayIndex int // the bar of the long or short day
		hours    time.Duration
		start    string // its start in UTC
	}{
		{"spring forward", "2026-03-31T12:00:00Z", DailyBars - 3, 23 * time.Hour, "2026-03-28T23:00:00Z"},
		{"fall back", "2026-10-27T12:00:00Z", DailyBars - 3, 25 * time.Hour, "2026-10-24T22:00:00Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now := utc(t, tt.now)
			// One event in every hour of the 31 days.
			var buckets []gateway.HourBucket
			fetch := dailyFetchHours(now, vienna)
			for h := now.Truncate(time.Hour); h.After(now.Add(-time.Duration(fetch) * time.Hour)); h = h.Add(-time.Hour) {
				buckets = append(buckets, gateway.HourBucket{Hour: h, Count: 1})
			}
			chart := dailyChart(eventsAt(now, fetch, buckets...), now.Add(-100*24*time.Hour), vienna)

			if len(chart.Bars) != DailyBars || chart.Approximate {
				t.Fatalf("%d bars, approximate %v", len(chart.Bars), chart.Approximate)
			}
			bar := chart.Bars[tt.dayIndex]
			if !bar.Start.UTC().Equal(utc(t, tt.start)) || bar.End.Sub(bar.Start) != tt.hours {
				t.Errorf("day = %s to %s", bar.Start, bar.End)
			}
			if bar.Count != int(tt.hours/time.Hour) {
				t.Errorf("day has %d events, want %d", bar.Count, tt.hours/time.Hour)
			}
			for i, b := range chart.Bars {
				h, m, _ := b.Start.In(vienna).Clock()
				if h != 0 || m != 0 {
					t.Errorf("bar %d starts at %s, not at local midnight", i, b.Start.In(vienna))
				}
				if i < DailyBars-1 && (b.Partial || b.Count == 0) {
					t.Errorf("bar %d = %+v", i, b)
				}
			}
			if today := chart.Bars[DailyBars-1]; !today.Partial || today.Count == 0 {
				t.Errorf("today = %+v", today)
			}
		})
	}
}

func TestDailyChartShowsNoDataBeforeTheOldestEvent(t *testing.T) {
	vienna := mustLoad(t, "Europe/Vienna")
	now := utc(t, "2026-06-15T10:30:00Z")
	first := utc(t, "2026-06-10T14:00:00Z") // 16:00 on the 10th in Vienna
	es := eventsAt(now, dailyFetchHours(now, vienna),
		gateway.HourBucket{Hour: utc(t, "2026-06-15T09:00:00Z"), Count: 4},
		gateway.HourBucket{Hour: utc(t, "2026-06-10T14:00:00Z"), Count: 5},
	)
	chart := dailyChart(es, first, vienna)
	for i, bar := range chart.Bars {
		day := bar.Start.In(vienna).Day()
		wantNoData := i < DailyBars-6 // the 10th is the sixth bar from the end
		if bar.NoData != wantNoData {
			t.Errorf("day %d: NoData = %v, want %v", day, bar.NoData, wantNoData)
		}
		if bar.NoData && bar.Count != 0 {
			t.Errorf("day %d carries a count", day)
		}
	}
	tenth := chart.Bars[DailyBars-6]
	if tenth.NoData || tenth.Count != 5 {
		t.Errorf("the day of the first event = %+v; it has data", tenth)
	}
	if chart.Bars[DailyBars-5].NoData || chart.Bars[DailyBars-5].Count != 0 {
		t.Error("a quiet day after the first event is a true zero")
	}
	if chart.Total != 9 || chart.Max != 5 {
		t.Errorf("total %d, max %d", chart.Total, chart.Max)
	}
}

func TestDailyChartWithoutAnyEventHasNoData(t *testing.T) {
	now := utc(t, "2026-06-15T10:30:00Z")
	chart := dailyChart(eventsAt(now, 744), time.Time{}, time.UTC)
	for i, bar := range chart.Bars {
		if !bar.NoData {
			t.Errorf("bar %d has data", i)
		}
	}
}

func TestDailyChartWithAGatewayClockBehindTheViewer(t *testing.T) {
	vienna := mustLoad(t, "Europe/Vienna")
	viewer := utc(t, "2026-06-15T22:02:00Z")   // 00:02 on the 16th in Vienna
	gatewayNow := viewer.Add(-5 * time.Minute) // still the 15th in Vienna
	fetch := dailyFetchHours(viewer, vienna)
	var buckets []gateway.HourBucket
	for h := gatewayNow.Truncate(time.Hour); h.After(gatewayNow.Add(-time.Duration(fetch) * time.Hour)); h = h.Add(-time.Hour) {
		buckets = append(buckets, gateway.HourBucket{Hour: h, Count: 1})
	}
	chart := dailyChart(eventsAt(gatewayNow, fetch, buckets...), viewer.Add(-100*24*time.Hour), vienna)
	oldest := chart.Bars[0]
	if want := int(oldest.End.Sub(oldest.Start) / time.Hour); oldest.Count != want {
		t.Errorf("the oldest day has %d events, want %d: it is cut off", oldest.Count, want)
	}
}

func TestDailyChartIsApproximateForOffsetsOfHalfAnHour(t *testing.T) {
	kolkata := mustLoad(t, "Asia/Kolkata")
	now := utc(t, "2026-06-15T10:30:00Z")
	chart := dailyChart(eventsAt(now, dailyFetchHours(now, kolkata)), now.Add(-90*24*time.Hour), kolkata)
	if !chart.Approximate {
		t.Error("UTC+5:30 must be marked approximate")
	}
	if utcChart := dailyChart(eventsAt(now, 744), now.Add(-90*24*time.Hour), time.UTC); utcChart.Approximate {
		t.Error("UTC must not be approximate")
	}
}

func TestDailyFetchHoursCoverTheOldestDay(t *testing.T) {
	vienna := mustLoad(t, "Europe/Vienna")
	for _, now := range []string{"2026-06-15T10:30:00Z", "2026-03-31T12:00:00Z", "2026-10-27T12:00:00Z", "2026-06-15T22:00:00Z"} {
		at := utc(t, now)
		hours := dailyFetchHours(at, vienna)
		oldest := dailyStart(at, vienna, DailyBars-1)
		// A day of margin for a gateway clock behind the viewer's, at most
		// two hours more.
		margin := clockMarginHours * time.Hour
		if since := at.Add(-time.Duration(hours) * time.Hour); oldest.Sub(since) < margin || oldest.Sub(since) > margin+2*time.Hour {
			t.Errorf("%s: the period starts %s, the oldest day %s", now, since, oldest)
		}
		if hours > gateway.MaxEventHours {
			t.Errorf("%d hours exceed the gateway limit", hours)
		}
	}
}

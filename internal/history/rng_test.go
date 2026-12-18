// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package history

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Skipf("no time zone database: %v", err)
	}
	return loc
}

func TestLocalTimesAreConvertedToInstants(t *testing.T) {
	vienna := zone(t, "Europe/Vienna")
	tests := []struct {
		loc  *time.Location
		in   string
		want string
	}{
		{vienna, "2026-12-01T08:00", "2026-12-01T07:00:00Z"},
		{vienna, "2026-07-01T08:00", "2026-07-01T06:00:00Z"},
		{vienna, "2026-07-01T08:00:30", "2026-07-01T06:00:30Z"},
		{time.UTC, "2026-07-01T08:00", "2026-07-01T08:00:00Z"},
		{zone(t, "America/New_York"), "2026-07-01T08:00", "2026-07-01T12:00:00Z"},
		// The day before and after the changes are plain days.
		{vienna, "2026-03-29T01:59", "2026-03-29T00:59:00Z"},
		{vienna, "2026-03-29T03:00", "2026-03-29T01:00:00Z"},
		{vienna, "2026-10-25T01:59", "2026-10-24T23:59:00Z"},
		{vienna, "2026-10-25T03:00", "2026-10-25T02:00:00Z"},
	}
	for _, tt := range tests {
		got, err := ParseLocal(tt.loc, tt.in)
		if err != nil || got.UTC().Format(time.RFC3339) != tt.want {
			t.Errorf("%s in %s = %v, %v; want %s", tt.in, tt.loc, got, err, tt.want)
		}
	}
}

func TestATimeThatDaylightSavingTimeSkipsOrRepeatsIsRejected(t *testing.T) {
	vienna := zone(t, "Europe/Vienna")
	tests := []struct {
		loc  *time.Location
		in   string
		want string
	}{
		{vienna, "2026-03-29T02:00", "does not exist"},
		{vienna, "2026-03-29T02:30", "does not exist"},
		{vienna, "2026-10-25T02:00", "happens twice"},
		{vienna, "2026-10-25T02:30", "happens twice"},
		{zone(t, "America/New_York"), "2026-03-08T02:30", "does not exist"},
		{zone(t, "America/New_York"), "2026-11-01T01:30", "happens twice"},
	}
	for _, tt := range tests {
		got, err := ParseLocal(tt.loc, tt.in)
		var rangeErr *RangeError
		if !errors.As(err, &rangeErr) || !strings.Contains(err.Error(), tt.want) || !got.IsZero() {
			t.Errorf("%s in %s = %v, %v; want an error with %q", tt.in, tt.loc, got, err, tt.want)
		}
	}
}

func TestTheSameWallClockIsAnotherInstantInAnotherZone(t *testing.T) {
	// Two container time zones (K5): the same input means different instants.
	a, _ := ParseLocal(zone(t, "Europe/Vienna"), "2026-12-01T08:00")
	b, _ := ParseLocal(zone(t, "America/New_York"), "2026-12-01T08:00")
	if got := b.Sub(a); got != 6*time.Hour {
		t.Errorf("difference = %v, want 6h", got)
	}
}

func TestLocalTimeInputThatCannotBeRead(t *testing.T) {
	for _, in := range []string{"", "  ", "yesterday", "2026-12-01", "2026-13-01T08:00", "2026-02-30T08:00", "01.12.2026 08:00", "2026-12-01T25:00"} {
		if got, err := ParseLocal(time.UTC, in); err == nil || !got.IsZero() {
			t.Errorf("%q = %v, %v; want an error", in, got, err)
		}
	}
}

func TestParseRange(t *testing.T) {
	vienna := zone(t, "Europe/Vienna")
	tests := []struct {
		name, from, to string
		want           Preset
		err            string
	}{
		{"", "", "", Last24Hours, ""},
		{"24h", "", "", Last24Hours, ""},
		{"7d", "", "", Last7Days, ""},
		{"1m", "", "", LastMonth, ""},
		{"1m", "2026-12-01T08:00", "2026-12-02T08:00", LastMonth, ""},
		{"custom", "2026-12-01T08:00", "2026-12-02T08:00", Custom, ""},
		{"", "2026-12-01T08:00", "2026-12-02T08:00", Custom, ""},
		{"custom", "2026-11-18T08:00", "2026-12-18T08:00", Custom, ""},
		{"custom", "2026-11-18T07:59", "2026-12-18T08:00", "", "longer than one calendar month"},
		{"custom", "2026-01-01T00:00", "2026-12-18T08:00", "", "longer than one calendar month"},
		{"custom", "2026-12-02T08:00", "2026-12-01T08:00", "", "start must be before the end"},
		{"custom", "2026-12-01T08:00", "2026-12-01T08:00", "", "start must be before the end"},
		{"custom", "", "2026-12-02T08:00", "", "Start: Enter a date"},
		{"custom", "2026-12-01T08:00", "", "", "End: Enter a date"},
		{"custom", "2026-12-01T08:00", "soon", "", "End: Enter a date"},
		{"custom", "2026-03-29T02:30", "2026-03-30T08:00", "", "Start: "},
		{"custom", "2026-03-28T08:00", "2026-10-25T02:30", "", "End: "},
		{"forever", "", "", "", "not known"},
	}
	for _, tt := range tests {
		got, err := ParseRange(vienna, tt.name, tt.from, tt.to)
		if tt.err != "" {
			var rangeErr *RangeError
			if !errors.As(err, &rangeErr) || !strings.Contains(err.Error(), tt.err) {
				t.Errorf("%+v: err = %v, want %q", tt, err, tt.err)
			}
			continue
		}
		if err != nil || got.Preset != tt.want {
			t.Errorf("%+v: %+v, %v", tt, got, err)
		}
	}
}

func TestTheLimitOfOneCalendarMonthFollowsTheCalendar(t *testing.T) {
	vienna := zone(t, "Europe/Vienna")
	tests := []struct {
		end, want string
	}{
		{"2026-12-18T08:00", "2026-11-18T08:00"},
		{"2026-03-31T08:00", "2026-02-28T08:00"},
		{"2028-03-31T08:00", "2028-02-29T08:00"},
		{"2026-01-31T08:00", "2025-12-31T08:00"},
		{"2026-03-30T08:00", "2026-02-28T08:00"},
		// Over the change to summer time the skipped wall clock moves on.
		{"2026-04-29T02:30", "2026-03-29T03:30"},
		{"2026-04-30T08:00", "2026-03-30T08:00"},
	}
	for _, tt := range tests {
		end, err := ParseLocal(vienna, tt.end)
		if err != nil {
			t.Errorf("%s: %v", tt.end, err)
			continue
		}
		if got := EarliestStart(end, vienna).In(vienna).Format(inputMinutes); got != tt.want {
			t.Errorf("one month before %s = %s, want %s", tt.end, got, tt.want)
		}
	}
}

func TestPresetsCountCalendarDaysAndMonths(t *testing.T) {
	vienna := zone(t, "Europe/Vienna")
	now := time.Date(2026, 4, 1, 10, 0, 0, 0, vienna).UTC()

	start, end := Range{}.Resolve(now, vienna)
	if !end.Equal(now) || end.Sub(start) != 24*time.Hour {
		t.Errorf("24 hours: %v to %v", start, end)
	}

	// 7 days back from 1 April 10:00 (summer time) is 25 March 10:00
	// (winter time): 167 hours, the same time of day.
	start, end = Range{Preset: Last7Days}.Resolve(now, vienna)
	if got := start.In(vienna).Format(inputMinutes); got != "2026-03-25T10:00" || end.Sub(start) != 167*time.Hour {
		t.Errorf("7 days: %s, %v", got, end.Sub(start))
	}
	week := start

	start, end = Range{Preset: LastMonth}.Resolve(now, vienna)
	if got := start.In(vienna).Format(inputMinutes); got != "2026-03-01T10:00" || !end.Equal(now) {
		t.Errorf("1 month: %s to %v", got, end)
	}

	// Another zone, another start for the same instant: New York changed its
	// clocks on 8 March, so its last 7 days are a full 168 hours, Vienna's
	// only 167.
	ny := zone(t, "America/New_York")
	startNY, endNY := Range{Preset: Last7Days}.Resolve(now, ny)
	if endNY.Sub(startNY) != 168*time.Hour || startNY.Equal(week) {
		t.Errorf("7 days in New York: %s (%v), Vienna %s", startNY, endNY.Sub(startNY), week)
	}
}

func TestYearsOutsideTheInputRangeAreRejected(t *testing.T) {
	for _, in := range []string{"1969-12-31T23:59", "2201-01-01T00:00", "2300-06-01T12:00"} {
		if _, err := ParseLocal(time.UTC, in); err == nil || !strings.Contains(err.Error(), "1970 to 2200") {
			t.Errorf("%s: %v, want a year error", in, err)
		}
	}
	if _, err := ParseLocal(time.UTC, "2200-12-31T23:59"); err != nil {
		t.Errorf("2200: %v", err)
	}
}

func TestRangesAreCachedByWhatTheyAre(t *testing.T) {
	a := Range{Preset: Custom, Start: time.Unix(100, 0), End: time.Unix(200, 0)}
	b := Range{Preset: Custom, Start: time.Unix(100, 0), End: time.Unix(201, 0)}
	week, month := Range{Preset: Last7Days}, Range{Preset: LastMonth}
	if a.key() == b.key() || (Range{}).key() != string(Last24Hours) || week.key() == month.key() {
		t.Errorf("keys: %q %q %q", a.key(), b.key(), Range{}.key())
	}
}

// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package history

import (
	"fmt"
	"strings"
	"time"
)

// Preset names a range of the history view.
type Preset string

// The ranges the view offers. Custom is a start and an end the user typed.
const (
	Last24Hours Preset = "24h"
	Last7Days   Preset = "7d"
	LastMonth   Preset = "1m"
	Custom      Preset = "custom"
)

// Range is the period of a history, [Start, End). The three presets move
// with the time of the read and have no Start and End of their own; Custom
// has both. The zero Range is the last 24 hours.
type Range struct {
	Preset     Preset
	Start, End time.Time
}

// Label names the range for a heading.
func (r Range) Label() string {
	switch r.Preset {
	case Last7Days:
		return "Last 7 days"
	case LastMonth:
		return "Last month"
	case Custom:
		return "Custom range"
	}
	return "Last 24 hours"
}

// key tells ranges apart in the cache. A preset keeps one entry however far
// the time has moved on.
func (r Range) key() string {
	if r.Preset == Custom {
		return fmt.Sprintf("custom|%d|%d", r.Start.UnixMilli(), r.End.UnixMilli())
	}
	if r.Preset == "" {
		return string(Last24Hours)
	}
	return string(r.Preset)
}

// Resolve gives the period of the range for a read that starts at now. The
// 24 hours are 24 hours on the clock; "7 days" and "1 month" are calendar
// days and months in loc, counted back from now at the same time of day.
func (r Range) Resolve(now time.Time, loc *time.Location) (start, end time.Time) {
	switch r.Preset {
	case Custom:
		return r.Start.UTC(), r.End.UTC()
	case Last7Days:
		end = now.UTC().Truncate(time.Millisecond)
		return end.In(loc).AddDate(0, 0, -7).UTC(), end
	case LastMonth:
		end = now.UTC().Truncate(time.Millisecond)
		return monthBefore(end, loc), end
	}
	end = now.UTC().Truncate(time.Millisecond)
	return end.Add(-24 * time.Hour), end
}

// monthBefore is the same day and time of day one calendar month earlier in
// loc. A day the earlier month does not have (31 March) becomes the last day
// of that month (28 February), not the first of the next.
func monthBefore(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	year, month, day := l.Date()
	month--
	if month == 0 {
		month, year = time.December, year-1
	}
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return time.Date(year, month, min(day, last), l.Hour(), l.Minute(), l.Second(), l.Nanosecond(), loc).UTC()
}

// EarliestStart is how far back a range that ends at end may begin: one
// calendar month.
func EarliestStart(end time.Time, loc *time.Location) time.Time { return monthBefore(end, loc) }

// RangeError is a range the user gave that cannot be used. Its text says what
// is wrong and what to do; it holds no gateway detail.
type RangeError struct{ Message string }

func (e *RangeError) Error() string { return e.Message }

func rangeError(format string, args ...any) error {
	return &RangeError{Message: fmt.Sprintf(format, args...)}
}

// Validate checks a range of the user: a Custom range must start before it
// ends and not be longer than one calendar month (spec 3.6). Presets are
// always valid.
func (r Range) Validate(loc *time.Location) error {
	switch r.Preset {
	case "", Last24Hours, Last7Days, LastMonth:
		return nil
	case Custom:
	default:
		return rangeError("This range is not known.")
	}
	if !r.Start.Before(r.End) {
		return rangeError("The start must be before the end.")
	}
	if earliest := EarliestStart(r.End, loc); r.Start.Before(earliest) {
		return rangeError("The range is longer than one calendar month. For this end, the start can be %s at the earliest (%s).",
			earliest.In(loc).Format("2 Jan 2006, 15:04 MST"), loc)
	}
	return nil
}

const (
	inputMinutes = "2006-01-02T15:04"
	inputSeconds = "2006-01-02T15:04:05"
	// minYear and maxYear bound the input: a KNX bus has no events before
	// 1970, and times far ahead do not fit the history's rows (series.go).
	minYear = 1970
	maxYear = 2200
)

// ParseRange reads the range of a request: the name of a preset, or "custom"
// with a start and an end as the user typed them in loc ("2026-12-01T08:00").
// A start or an end given without a name makes it custom. Anything that
// cannot be read, that falls into the hour that daylight saving time skips or
// repeats, or that is longer than a calendar month is an error with a text for
// the user, never a guess.
func ParseRange(loc *time.Location, name, from, to string) (Range, error) {
	preset := Preset(name)
	if preset == "" && (from != "" || to != "") {
		preset = Custom
	}
	switch preset {
	case "", Last24Hours:
		return Range{Preset: Last24Hours}, nil
	case Last7Days, LastMonth:
		return Range{Preset: preset}, nil
	case Custom:
	default:
		return Range{}, rangeError("This range is not known.")
	}

	start, err := ParseLocal(loc, from)
	if err != nil {
		return Range{}, rangeError("Start: %s", err)
	}
	end, err := ParseLocal(loc, to)
	if err != nil {
		return Range{}, rangeError("End: %s", err)
	}
	r := Range{Preset: Custom, Start: start, End: end}
	if err := r.Validate(loc); err != nil {
		return Range{}, err
	}
	return r, nil
}

// ParseLocal reads a time typed in loc as "2006-01-02T15:04" (seconds are
// allowed) and returns the instant it names. A time that does not exist
// because the clocks skip it, or that exists twice because they go back, is
// an error: which instant the user means cannot be known.
func ParseLocal(loc *time.Location, s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, rangeError("Enter a date and time.")
	}
	wall, err := time.Parse(inputMinutes, s)
	if err != nil {
		wall, err = time.Parse(inputSeconds, s)
	}
	if err != nil {
		return time.Time{}, rangeError("Enter a date and time like 2026-12-01T08:00.")
	}
	if y := wall.Year(); y < minYear || y > maxYear {
		return time.Time{}, rangeError("Enter a year from %d to %d.", minYear, maxYear)
	}

	// The instants that show this wall clock in loc: one for each UTC offset
	// that loc has around then, if it has the wall clock under it.
	var instants []time.Time
	offsets := map[int]bool{}
	for d := -36 * time.Hour; d <= 36*time.Hour; d += 6 * time.Hour {
		_, offset := wall.Add(d).In(loc).Zone()
		if offsets[offset] {
			continue
		}
		offsets[offset] = true
		candidate := wall.Add(-time.Duration(offset) * time.Second)
		if _, got := candidate.In(loc).Zone(); got == offset {
			instants = append(instants, candidate)
		}
	}
	switch len(instants) {
	case 1:
		return instants[0], nil
	case 0:
		return time.Time{}, rangeError("%s does not exist in %s: the clocks skip it when daylight saving time starts. Choose another time.", wall.Format("2 Jan 2006, 15:04"), loc)
	}
	return time.Time{}, rangeError("%s happens twice in %s: the clocks go back when daylight saving time ends. Choose a time outside that hour.", wall.Format("2 Jan 2006, 15:04"), loc)
}

// Package repeat turns a recurrence rule into dates and turns a date and a wall
// time into an instant. The two jobs are kept apart on purpose. A rule lands on
// calendar days, which have no time zone and so no daylight saving, so working
// out the next day is simple arithmetic. Turning that day and a time such as
// 9:00 into a real moment is where daylight saving bites, so that is done on its
// own, late, and by the rules of the calendar standard, RFC 5545.
package repeat

import (
	"errors"
	"fmt"
	"time"

	"github.com/teambition/rrule-go"
)

// DateLayout is the text form of a calendar day used across the app.
const DateLayout = "2006-01-02"

// TimeLayout is the text form of a wall time used across the app.
const TimeLayout = "15:04"

var ErrNoOccurrence = errors.New("the rule has no date after that one")

// ParseDate reads a YYYY-MM-DD day as a UTC midnight time. UTC is only a
// carrier here; the value stands for a calendar day, not a moment.
func ParseDate(s string) (time.Time, error) {
	return time.ParseInLocation(DateLayout, s, time.UTC)
}

// FormatDate writes a day as YYYY-MM-DD.
func FormatDate(t time.Time) string { return t.Format(DateLayout) }

// NextDate returns the first day the rule lands on strictly after the given
// day. rule is an RFC 5545 RRULE body such as FREQ=MONTHLY;BYMONTHDAY=1. start
// is the day the series begins. Both days are plain calendar days. A rule that
// asks for the 31st skips the months that have no 31st, and a rule for 29
// February skips the years that are not leap years, because that is what the
// standard says and what the recurrence library does.
func NextDate(rule string, start, after time.Time) (time.Time, error) {
	opt, err := rrule.StrToROption(rule)
	if err != nil {
		return time.Time{}, fmt.Errorf("bad repeat rule: %w", err)
	}
	opt.Dtstart = midnightUTC(start)
	r, err := rrule.NewRRule(*opt)
	if err != nil {
		return time.Time{}, fmt.Errorf("bad repeat rule: %w", err)
	}
	next := r.After(midnightUTC(after), false)
	if next.IsZero() {
		return time.Time{}, ErrNoOccurrence
	}
	return next, nil
}

// Moment turns a calendar day and an optional wall time into an instant in the
// given location. An empty hhmm means the start of that day. On the two days a
// year the clocks change, it follows RFC 5545: a wall time that does not exist
// (the spring gap) is read with the offset from before the gap, and a wall time
// that happens twice (the autumn overlap) is read as its first occurrence.
func Moment(day time.Time, hhmm string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		return time.Time{}, errors.New("no location")
	}
	hh, mm := 0, 0
	if hhmm != "" {
		t, err := time.Parse(TimeLayout, hhmm)
		if err != nil {
			return time.Time{}, fmt.Errorf("bad time %q: %w", hhmm, err)
		}
		hh, mm = t.Hour(), t.Minute()
	}
	day = midnightUTC(day)
	return localize(day.Year(), day.Month(), day.Day(), hh, mm, loc), nil
}

// localize interprets a wall time in loc. It works out the two offsets in play
// on that day and chooses between them the way RFC 5545 does.
func localize(y int, mo time.Month, d, hh, mm int, loc *time.Location) time.Time {
	_, offStart := time.Date(y, mo, d, 0, 0, 0, 0, loc).Zone()
	_, offEnd := time.Date(y, mo, d, 23, 59, 59, 0, loc).Zone()

	candStart := withOffset(y, mo, d, hh, mm, offStart)
	if offStart == offEnd {
		return candStart
	}
	candEnd := withOffset(y, mo, d, hh, mm, offEnd)

	startReal := sameWall(candStart, loc, hh, mm)
	endReal := sameWall(candEnd, loc, hh, mm)
	switch {
	case startReal && endReal:
		// The wall time happens twice. The standard takes the first, which is
		// the offset in force earlier in the day.
		if candStart.Before(candEnd) {
			return candStart
		}
		return candEnd
	case startReal:
		return candStart
	case endReal:
		return candEnd
	default:
		// The wall time does not exist. The standard reads it with the offset
		// from before the gap, which is the one earlier in the day.
		return candStart
	}
}

// withOffset builds the instant for a wall time read at a fixed offset.
func withOffset(y int, mo time.Month, d, hh, mm, off int) time.Time {
	return time.Date(y, mo, d, hh, mm, 0, 0, time.FixedZone("", off))
}

// sameWall reports whether t, seen in loc, still shows the wall time asked for.
func sameWall(t time.Time, loc *time.Location, hh, mm int) bool {
	l := t.In(loc)
	return l.Hour() == hh && l.Minute() == mm
}

func midnightUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

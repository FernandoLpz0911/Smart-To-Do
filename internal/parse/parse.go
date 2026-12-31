// Package parse reads one line of plain text into the parts of a task: a title,
// an optional day and time, and an optional repeat rule. It uses plain rules,
// not a language model, so it is fast, works offline, and can be tested against
// a table of examples. It also returns a short note of what it understood, so
// the person can see it got the line right and fix it when it did not.
package parse

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Result is what one line of text was understood to mean.
type Result struct {
	Title   string
	DueOn   string // YYYY-MM-DD, or empty
	DueTime string // HH:MM, or empty
	Repeat  string // an RFC 5545 RRULE body, or empty
	Note    string // a human sentence describing the above
}

var weekdays = map[string]time.Weekday{
	"sunday": time.Sunday, "sun": time.Sunday,
	"monday": time.Monday, "mon": time.Monday,
	"tuesday": time.Tuesday, "tue": time.Tuesday, "tues": time.Tuesday,
	"wednesday": time.Wednesday, "wed": time.Wednesday,
	"thursday": time.Thursday, "thu": time.Thursday, "thur": time.Thursday, "thurs": time.Thursday,
	"friday": time.Friday, "fri": time.Friday,
	"saturday": time.Saturday, "sat": time.Saturday,
}

var byday = map[time.Weekday]string{
	time.Monday: "MO", time.Tuesday: "TU", time.Wednesday: "WE",
	time.Thursday: "TH", time.Friday: "FR", time.Saturday: "SA", time.Sunday: "SU",
}

var months = map[string]time.Month{
	"jan": 1, "january": 1, "feb": 2, "february": 2, "mar": 3, "march": 3,
	"apr": 4, "april": 4, "may": 5, "jun": 6, "june": 6, "jul": 7, "july": 7,
	"aug": 8, "august": 8, "sep": 9, "sept": 9, "september": 9, "oct": 10, "october": 10,
	"nov": 11, "november": 11, "dec": 12, "december": 12,
}

var monthAlt = `jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|jul(?:y)?|aug(?:ust)?|sep(?:t|tember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?`
var weekdayAlt = `sun(?:day)?|mon(?:day)?|tue(?:s|sday)?|wed(?:nesday)?|thu(?:r|rs|rsday)?|fri(?:day)?|sat(?:urday)?`

var (
	reEveryOrdinal = regexp.MustCompile(`(?i)\bevery\s+(\d{1,2})(?:st|nd|rd|th)(?:\s+of\s+the\s+month)?\b`)
	reEveryWeekday = regexp.MustCompile(`(?i)\bevery\s+weekday\b`)
	reEveryNamed   = regexp.MustCompile(`(?i)\bevery\s+(` + weekdayAlt + `)\b`)
	reEveryUnit    = regexp.MustCompile(`(?i)\bevery\s+(day|week|month|year)\b`)

	reClock12 = regexp.MustCompile(`(?i)(?:\b(?:at|by)\s+)?(\d{1,2})(?::(\d{2}))?\s*(am|pm)\b`)
	reClock24 = regexp.MustCompile(`(?i)(?:\b(?:at|by)\s+)?\b([01]?\d|2[0-3]):([0-5]\d)\b`)
	reNoon    = regexp.MustCompile(`(?i)(?:\b(?:at|by)\s+)?\b(noon|midnight)\b`)

	reISODate  = regexp.MustCompile(`(?i)(?:\b(?:on|by|this)\s+)?\b(\d{4})-(\d{2})-(\d{2})\b`)
	reMonthDay = regexp.MustCompile(`(?i)(?:\b(?:on|by|this)\s+)?\b(` + monthAlt + `)\s+(\d{1,2})\b`)
	reDayMonth = regexp.MustCompile(`(?i)(?:\b(?:on|by|this)\s+)?\b(\d{1,2})\s+(` + monthAlt + `)\b`)
	reRelDay   = regexp.MustCompile(`(?i)(?:\b(?:on|by|this)\s+)?\b(today|tonight|tomorrow)\b`)
	reNamedDay = regexp.MustCompile(`(?i)(?:\b(?:on|by|this)\s+)?\b(next\s+)?(` + weekdayAlt + `)\b`)
	reSpaces   = regexp.MustCompile(`\s+`)
)

type cut struct{ start, end int }

// Parse reads line as of now, in loc. now should already be in loc.
func Parse(line string, now time.Time, loc *time.Location) Result {
	if loc == nil {
		loc = time.UTC
	}
	var cuts []cut
	res := Result{}

	// Repeat rules first, so that "every monday" is not mistaken for a one-off
	// "monday".
	if m := reEveryOrdinal.FindStringSubmatchIndex(line); m != nil {
		n, _ := strconv.Atoi(line[m[2]:m[3]])
		if n >= 1 && n <= 31 {
			res.Repeat = fmt.Sprintf("FREQ=MONTHLY;BYMONTHDAY=%d", n)
			cuts = append(cuts, cut{m[0], m[1]})
		}
	}
	if res.Repeat == "" {
		if m := reEveryWeekday.FindStringIndex(line); m != nil {
			res.Repeat = "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR"
			cuts = append(cuts, cut{m[0], m[1]})
		} else if m := reEveryNamed.FindStringSubmatchIndex(line); m != nil {
			wd := weekdays[strings.ToLower(line[m[2]:m[3]])]
			res.Repeat = "FREQ=WEEKLY;BYDAY=" + byday[wd]
			cuts = append(cuts, cut{m[0], m[1]})
		} else if m := reEveryUnit.FindStringSubmatchIndex(line); m != nil {
			switch strings.ToLower(line[m[2]:m[3]]) {
			case "day":
				res.Repeat = "FREQ=DAILY"
			case "week":
				res.Repeat = "FREQ=WEEKLY"
			case "month":
				res.Repeat = "FREQ=MONTHLY"
			case "year":
				res.Repeat = "FREQ=YEARLY"
			}
			cuts = append(cuts, cut{m[0], m[1]})
		}
	}

	// Time of day.
	if m := reNoon.FindStringSubmatchIndex(line); m != nil {
		if strings.EqualFold(line[m[2]:m[3]], "noon") {
			res.DueTime = "12:00"
		} else {
			res.DueTime = "00:00"
		}
		cuts = append(cuts, cut{m[0], m[1]})
	} else if m := reClock12.FindStringSubmatchIndex(line); m != nil {
		h, _ := strconv.Atoi(line[m[2]:m[3]])
		min := 0
		if m[4] >= 0 {
			min, _ = strconv.Atoi(line[m[4]:m[5]])
		}
		pm := strings.EqualFold(line[m[6]:m[7]], "pm")
		if h >= 1 && h <= 12 {
			if pm && h != 12 {
				h += 12
			}
			if !pm && h == 12 {
				h = 0
			}
			res.DueTime = fmt.Sprintf("%02d:%02d", h, min)
			cuts = append(cuts, cut{m[0], m[1]})
		}
	} else if m := reClock24.FindStringSubmatchIndex(line); m != nil {
		h, _ := strconv.Atoi(line[m[2]:m[3]])
		min, _ := strconv.Atoi(line[m[4]:m[5]])
		res.DueTime = fmt.Sprintf("%02d:%02d", h, min)
		cuts = append(cuts, cut{m[0], m[1]})
	}

	// A one-off day, only when there is no repeat rule. A repeat already says
	// when, and a day word there is part of the rule.
	if res.Repeat == "" {
		res.DueOn, cuts = parseDay(line, now, cuts)
	}

	res.Title = title(line, cuts)
	res.Note = note(res)
	return res
}

func parseDay(line string, now time.Time, cuts []cut) (string, []cut) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	if m := reISODate.FindStringSubmatchIndex(line); m != nil {
		return line[m[0]:m[1]], append(cuts, cut{m[0], m[1]})
	}
	if m := reMonthDay.FindStringSubmatchIndex(line); m != nil {
		mo := months[strings.ToLower(line[m[2]:m[3]])]
		d, _ := strconv.Atoi(line[m[4]:m[5]])
		return resolveMonthDay(mo, d, today), append(cuts, cut{m[0], m[1]})
	}
	if m := reDayMonth.FindStringSubmatchIndex(line); m != nil {
		d, _ := strconv.Atoi(line[m[2]:m[3]])
		mo := months[strings.ToLower(line[m[4]:m[5]])]
		return resolveMonthDay(mo, d, today), append(cuts, cut{m[0], m[1]})
	}
	if m := reRelDay.FindStringSubmatchIndex(line); m != nil {
		switch strings.ToLower(line[m[2]:m[3]]) {
		case "tomorrow":
			today = today.AddDate(0, 0, 1)
		}
		return today.Format("2006-01-02"), append(cuts, cut{m[0], m[1]})
	}
	if m := reNamedDay.FindStringSubmatchIndex(line); m != nil {
		wd := weekdays[strings.ToLower(line[m[4]:m[5]])]
		next := nextWeekday(today, wd)
		if m[2] >= 0 { // "next" was present
			next = next.AddDate(0, 0, 7)
		}
		return next.Format("2006-01-02"), append(cuts, cut{m[0], m[1]})
	}
	return "", cuts
}

// resolveMonthDay turns a month and day with no year into the soonest such date
// that is today or later.
func resolveMonthDay(mo time.Month, d int, today time.Time) string {
	y := today.Year()
	cand := time.Date(y, mo, d, 0, 0, 0, 0, today.Location())
	if cand.Before(today) {
		cand = time.Date(y+1, mo, d, 0, 0, 0, 0, today.Location())
	}
	return cand.Format("2006-01-02")
}

// nextWeekday returns the soonest day on or after tomorrow whose weekday is wd.
func nextWeekday(today time.Time, wd time.Weekday) time.Time {
	delta := (int(wd) - int(today.Weekday()) + 7) % 7
	if delta == 0 {
		delta = 7
	}
	return today.AddDate(0, 0, delta)
}

// title is the line with the understood spans removed and the leftover
// connecting words (on, by, at) cleaned up.
func title(line string, cuts []cut) string {
	keep := []byte(line)
	for _, c := range cuts {
		for i := c.start; i < c.end && i < len(keep); i++ {
			keep[i] = ' '
		}
	}
	s := reSpaces.ReplaceAllString(string(keep), " ")
	return strings.TrimSpace(s)
}

func note(r Result) string {
	parts := []string{}
	if r.Repeat != "" {
		parts = append(parts, "repeats ("+r.Repeat+")")
	}
	if r.DueOn != "" {
		parts = append(parts, "due "+r.DueOn)
	}
	if r.DueTime != "" {
		parts = append(parts, "at "+r.DueTime)
	}
	if len(parts) == 0 {
		return "no date read"
	}
	return strings.Join(parts, ", ")
}

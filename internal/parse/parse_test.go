package parse

import (
	"testing"
	"time"
)

// The reference day is Friday 15 January 2027, so weekday and relative dates
// resolve to fixed values.
func ref(t *testing.T) (time.Time, *time.Location) {
	t.Helper()
	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Skipf("no tz database: %v", err)
	}
	return time.Date(2027, 1, 15, 10, 0, 0, 0, loc), loc
}

func TestParseTable(t *testing.T) {
	now, loc := ref(t)

	cases := []struct {
		line   string
		title  string
		due    string
		clock  string
		repeat string
	}{
		{"buy milk", "buy milk", "", "", ""},
		{"read the report", "read the report", "", "", ""},
		{"meet at the office", "meet at the office", "", "", ""},
		{"pay rent every 1st", "pay rent", "", "", "FREQ=MONTHLY;BYMONTHDAY=1"},
		{"meds every 15th of the month", "meds", "", "", "FREQ=MONTHLY;BYMONTHDAY=15"},
		{"water plants every day", "water plants", "", "", "FREQ=DAILY"},
		{"team sync every week", "team sync", "", "", "FREQ=WEEKLY"},
		{"review budget every month", "review budget", "", "", "FREQ=MONTHLY"},
		{"renew domain every year", "renew domain", "", "", "FREQ=YEARLY"},
		{"gym every monday", "gym", "", "", "FREQ=WEEKLY;BYDAY=MO"},
		{"standup every weekday 9am", "standup", "", "09:00", "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR"},
		{"call clinic tomorrow 2pm", "call clinic", "2027-01-16", "14:00", ""},
		{"submit report friday", "submit report", "2027-01-22", "", ""},
		{"finish slides by friday 5pm", "finish slides", "2027-01-22", "17:00", ""},
		{"call mom tonight", "call mom", "2027-01-15", "", ""},
		{"pay card next monday", "pay card", "2027-01-25", "", ""},
		{"dentist jan 20", "dentist", "2027-01-20", "", ""},
		{"dentist 20 jan", "dentist", "2027-01-20", "", ""},
		{"book flight jan 5", "book flight", "2028-01-05", "", ""},
		{"flight 2027-03-14 at 9:00", "flight", "2027-03-14", "09:00", ""},
		{"lunch at noon", "lunch", "", "12:00", ""},
		{"coffee 14:30", "coffee", "", "14:30", ""},
		{"alarm 12am", "alarm", "", "00:00", ""},
		{"deadline 12pm", "deadline", "", "12:00", ""},
	}

	for _, c := range cases {
		got := Parse(c.line, now, loc)
		if got.Title != c.title {
			t.Errorf("%q: title %q, want %q", c.line, got.Title, c.title)
		}
		if got.DueOn != c.due {
			t.Errorf("%q: due %q, want %q", c.line, got.DueOn, c.due)
		}
		if got.DueTime != c.clock {
			t.Errorf("%q: time %q, want %q", c.line, got.DueTime, c.clock)
		}
		if got.Repeat != c.repeat {
			t.Errorf("%q: repeat %q, want %q", c.line, got.Repeat, c.repeat)
		}
	}
}

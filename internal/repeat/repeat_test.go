package repeat

import (
	"errors"
	"testing"
	"time"
)

func day(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := ParseDate(s)
	if err != nil {
		t.Fatalf("bad test date %q: %v", s, err)
	}
	return d
}

func TestNextDateMonthlyFirst(t *testing.T) {
	got, err := NextDate("FREQ=MONTHLY;BYMONTHDAY=1", day(t, "2027-01-01"), day(t, "2027-01-15"))
	if err != nil {
		t.Fatal(err)
	}
	if FormatDate(got) != "2027-02-01" {
		t.Fatalf("got %s, want 2027-02-01", FormatDate(got))
	}
}

// The 31st of the month skips the months with no 31st.
func TestNextDateMonthly31Skips(t *testing.T) {
	// After 31 January the next 31st is 31 March, not an invented 31 February.
	got, err := NextDate("FREQ=MONTHLY;BYMONTHDAY=31", day(t, "2027-01-31"), day(t, "2027-01-31"))
	if err != nil {
		t.Fatal(err)
	}
	if FormatDate(got) != "2027-03-31" {
		t.Fatalf("got %s, want 2027-03-31", FormatDate(got))
	}
}

// 29 February lands only on leap years.
func TestNextDateFeb29Skips(t *testing.T) {
	got, err := NextDate("FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29", day(t, "2024-02-29"), day(t, "2024-02-29"))
	if err != nil {
		t.Fatal(err)
	}
	if FormatDate(got) != "2028-02-29" {
		t.Fatalf("got %s, want 2028-02-29", FormatDate(got))
	}
}

func TestNextDateBadRule(t *testing.T) {
	if _, err := NextDate("not a rule", day(t, "2027-01-01"), day(t, "2027-01-01")); err == nil {
		t.Fatal("want an error for a bad rule")
	}
}

func TestNextDateNoneLeft(t *testing.T) {
	_, err := NextDate("FREQ=DAILY;COUNT=1", day(t, "2027-01-01"), day(t, "2027-06-01"))
	if !errors.Is(err, ErrNoOccurrence) {
		t.Fatalf("want ErrNoOccurrence, got %v", err)
	}
}

func chicago(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Skipf("no tz database: %v", err)
	}
	return loc
}

// A 9:00 task stays at 9:00 on the day the clocks go forward.
func TestMomentNineAMAcrossSpringForward(t *testing.T) {
	loc := chicago(t)
	before, err := Moment(day(t, "2027-03-13"), "09:00", loc)
	if err != nil {
		t.Fatal(err)
	}
	after, err := Moment(day(t, "2027-03-14"), "09:00", loc)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []time.Time{before, after} {
		in := m.In(loc)
		if in.Hour() != 9 || in.Minute() != 0 {
			t.Fatalf("got %s, wanted the clock to read 09:00", in.Format("2006-01-02 15:04 MST"))
		}
	}
	// The gap means the two mornings are 23 hours apart, not 24.
	if d := after.Sub(before); d != 23*time.Hour {
		t.Fatalf("got %s between the mornings, want 23h", d)
	}
}

// A wall time that does not exist (the spring gap) is read with the offset from
// before the gap, which lands it one hour later on the clock.
func TestMomentNonexistentTimeUsesPreGapOffset(t *testing.T) {
	loc := chicago(t)
	m, err := Moment(day(t, "2027-03-14"), "02:30", loc)
	if err != nil {
		t.Fatal(err)
	}
	in := m.In(loc)
	if in.Hour() != 3 || in.Minute() != 30 {
		t.Fatalf("got %s, want the clock to read 03:30", in.Format("15:04 MST"))
	}
	// Read with the pre-gap offset (CST, -06:00): 02:30 - (-06:00) = 08:30 UTC.
	if u := m.UTC(); u.Hour() != 8 || u.Minute() != 30 {
		t.Fatalf("got %s UTC, want 08:30 UTC", u.Format("15:04"))
	}
}

// A wall time that happens twice (the autumn overlap) is read as its first
// occurrence, which is the earlier offset.
func TestMomentAmbiguousTimeTakesFirst(t *testing.T) {
	loc := chicago(t)
	m, err := Moment(day(t, "2027-11-07"), "01:30", loc)
	if err != nil {
		t.Fatal(err)
	}
	// First occurrence is still daylight time (CDT, -05:00): 01:30 + 05:00 = 06:30 UTC.
	if u := m.UTC(); u.Hour() != 6 || u.Minute() != 30 {
		t.Fatalf("got %s UTC, want 06:30 UTC (the first 01:30)", u.Format("15:04"))
	}
}

func TestMomentNoTimeIsStartOfDay(t *testing.T) {
	loc := chicago(t)
	m, err := Moment(day(t, "2027-06-01"), "", loc)
	if err != nil {
		t.Fatal(err)
	}
	in := m.In(loc)
	if in.Hour() != 0 || in.Minute() != 0 {
		t.Fatalf("got %s, want start of day", in.Format("15:04"))
	}
}

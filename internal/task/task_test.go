package task

import (
	"errors"
	"testing"
)

func TestStateValid(t *testing.T) {
	for _, s := range []State{Inbox, Today, Later, Done, Deleted} {
		if !s.Valid() {
			t.Errorf("%q should be valid", s)
		}
	}
	for _, s := range []State{"", "parked", "TODAY"} {
		if State(s).Valid() {
			t.Errorf("%q should not be valid", s)
		}
	}
}

func TestMoveToTodayRespectsLimit(t *testing.T) {
	from := Fields{Title: "pay rent", State: Inbox}

	if _, err := MoveTo(from, Today, TodayLimit-1); err != nil {
		t.Fatalf("under the limit should be allowed, got %v", err)
	}
	if _, err := MoveTo(from, Today, TodayLimit); !errors.Is(err, ErrTodayFull) {
		t.Fatalf("at the limit want ErrTodayFull, got %v", err)
	}
}

func TestMoveTodayToTodayNeverFull(t *testing.T) {
	from := Fields{Title: "already here", State: Today}
	if _, err := MoveTo(from, Today, TodayLimit+5); err != nil {
		t.Fatalf("a task already in today should not trip the limit, got %v", err)
	}
}

func TestMoveAwayFromTodayIgnoresLimit(t *testing.T) {
	from := Fields{Title: "defer me", State: Inbox}
	if _, err := MoveTo(from, Later, TodayLimit+9); err != nil {
		t.Fatalf("moving to later should ignore the today limit, got %v", err)
	}
}

func TestMoveToUnknownState(t *testing.T) {
	from := Fields{Title: "x", State: Inbox}
	if _, err := MoveTo(from, State("someday"), 0); !errors.Is(err, ErrUnknownState) {
		t.Fatalf("want ErrUnknownState, got %v", err)
	}
}

func TestMoveKeepsOtherFields(t *testing.T) {
	from := Fields{Title: "call clinic", State: Inbox, PlanWhen: "after lunch", DueOn: "2027-02-01", DueTime: "13:00"}
	got, err := MoveTo(from, Today, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := from
	want.State = Today
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

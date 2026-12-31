package task

import (
	"errors"
	"testing"
)

func TestClassify(t *testing.T) {
	base := Fields{Title: "write up", State: Inbox}

	cases := []struct {
		name   string
		before Fields
		after  Fields
		want   Kind
	}{
		{"rename", base, set(base, func(f *Fields) { f.Title = "write up notes" }), Renamed},
		{"move to today", base, set(base, func(f *Fields) { f.State = Today }), Moved},
		{"finish", set(base, func(f *Fields) { f.State = Today }), set(base, func(f *Fields) { f.State = Done }), Finished},
		{"delete", base, set(base, func(f *Fields) { f.State = Deleted }), Removed},
		{"no change", base, base, Moved},
	}
	for _, c := range cases {
		if got := Classify(c.before, c.after); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestUndoRestoresBefore(t *testing.T) {
	before := Fields{Title: "buy milk", State: Inbox}
	after := Fields{Title: "buy milk", State: Today}
	e := Event{Kind: Moved, Before: before, After: after}

	got, err := Undo(e, after)
	if err != nil {
		t.Fatal(err)
	}
	if got != before {
		t.Fatalf("got %+v, want %+v", got, before)
	}
}

func TestUndoRefusesWhenTaskChanged(t *testing.T) {
	before := Fields{Title: "buy milk", State: Inbox}
	after := Fields{Title: "buy milk", State: Today}
	e := Event{Kind: Moved, Before: before, After: after}

	movedOn := Fields{Title: "buy oat milk", State: Today}
	if _, err := Undo(e, movedOn); !errors.Is(err, ErrChanged) {
		t.Fatalf("want ErrChanged, got %v", err)
	}
}

func set(base Fields, f func(*Fields)) Fields {
	f(&base)
	return base
}

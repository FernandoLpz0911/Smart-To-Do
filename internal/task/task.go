// Package task holds the rules for a to-do item with no database and no web in
// sight. Everything here is a plain value, so the hard parts (the limit of
// three, moving between states, and undo) can be tested on their own.
package task

import "errors"

// State is where a task sits. A task is always in exactly one of these.
type State string

const (
	Inbox   State = "inbox"
	Today   State = "today"
	Later   State = "later"
	Done    State = "done"
	Deleted State = "deleted"
)

var known = map[State]bool{
	Inbox:   true,
	Today:   true,
	Later:   true,
	Done:    true,
	Deleted: true,
}

// Valid reports whether s is one of the five states.
func (s State) Valid() bool { return known[s] }

// TodayLimit is how many tasks the today list may hold. It is a design choice,
// not a law of nature; change it if three turns out to be the wrong number.
const TodayLimit = 3

var (
	ErrUnknownState = errors.New("unknown state")
	ErrTodayFull    = errors.New("today already holds three tasks")
	ErrChanged      = errors.New("the task changed since that action, so it was not undone")
)

// Fields are the parts of a task that an action can change. They are all
// comparable, so two sets can be checked for equality with ==, which is what
// undo relies on. Dates and times are kept as text in the forms the API uses
// (YYYY-MM-DD and HH:MM) and may be empty.
type Fields struct {
	Title    string
	State    State
	PlanWhen string
	DueOn    string
	DueTime  string
}

// MoveTo returns the fields a task should have after a move to next, or an
// error if the move is not allowed. todayCount is how many tasks are already in
// the today list, not counting this one. Moving a task that is already in today
// back to today is a no-op and never fails on the limit.
func MoveTo(current Fields, next State, todayCount int) (Fields, error) {
	if !next.Valid() {
		return Fields{}, ErrUnknownState
	}
	if next == Today && current.State != Today && todayCount >= TodayLimit {
		return Fields{}, ErrTodayFull
	}
	out := current
	out.State = next
	return out, nil
}

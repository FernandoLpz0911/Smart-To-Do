package task

// Kind names what an event did.
type Kind string

const (
	Created  Kind = "created"
	Moved    Kind = "moved"
	Renamed  Kind = "renamed"
	Finished Kind = "finished"
	Removed  Kind = "removed"
	Undone   Kind = "undone"
)

// Event records one change to a task: the fields before it and after it. The
// store writes one of these in the same transaction as the change, so history
// and undo come almost for free.
type Event struct {
	Kind   Kind
	Before Fields
	After  Fields
}

// Classify picks the kind for a change from before to after. A title change
// reads as a rename, a state change as a move (or a finish or a removal when
// the new state says so), and anything else as a plain move.
func Classify(before, after Fields) Kind {
	switch {
	case before == after:
		return Moved
	case after.State == Done && before.State != Done:
		return Finished
	case after.State == Deleted && before.State != Deleted:
		return Removed
	case before.State != after.State:
		return Moved
	case before.Title != after.Title:
		return Renamed
	default:
		return Moved
	}
}

// Undo returns the fields a task should be set back to in order to reverse e.
// It refuses when the task has moved on since e happened: current must still
// match what e left behind, or there is no safe value to restore and the caller
// is told the task changed.
func Undo(e Event, current Fields) (Fields, error) {
	if current != e.After {
		return Fields{}, ErrChanged
	}
	return e.Before, nil
}

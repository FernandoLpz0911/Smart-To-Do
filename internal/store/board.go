package store

import (
	"context"

	"github.com/FernandoLpz0911/smart-to-do/internal/task"
)

// Board is the whole set of tasks the page draws: the three lists it shows, in
// the order they were made. Done and deleted tasks are left out.
type Board struct {
	Today []Task `json:"today"`
	Inbox []Task `json:"inbox"`
	Later []Task `json:"later"`
}

// Board returns the user's today, inbox and later lists in one read.
func (s *Store) Board(ctx context.Context, u User) (Board, error) {
	rows, err := s.pool.Query(ctx,
		`select `+taskCols+` from tasks
		  where user_id=$1 and state in ('today','inbox','later')
		  order by created_at, id`, u.ID)
	if err != nil {
		return Board{}, err
	}
	defer rows.Close()

	b := Board{Today: []Task{}, Inbox: []Task{}, Later: []Task{}}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return Board{}, err
		}
		switch t.State {
		case task.Today:
			b.Today = append(b.Today, t)
		case task.Inbox:
			b.Inbox = append(b.Inbox, t)
		case task.Later:
			b.Later = append(b.Later, t)
		}
	}
	return b, rows.Err()
}

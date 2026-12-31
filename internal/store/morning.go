package store

import (
	"context"
	"time"

	"github.com/FernandoLpz0911/smart-to-do/internal/repeat"
	"github.com/FernandoLpz0911/smart-to-do/internal/task"
)

// maxCatchUp caps how many missed copies of one repeating task a single run will
// create, so a rule left alone for years cannot flood the inbox.
const maxCatchUp = 400

// AllUsers lists every user with their time zone, for the morning job to run
// each one in their own local morning.
func (s *Store) AllUsers(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, `select id, time_zone from users order by id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		var tz string
		if err := rows.Scan(&u.ID, &tz); err != nil {
			return nil, err
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			loc = time.UTC
		}
		u.Location = loc
		out = append(out, u)
	}
	return out, rows.Err()
}

// Morning runs the once-a-day work for one user as of the given day: it drops
// the tasks left in today back to the inbox, and it creates the copies of
// repeating tasks that have come due. It returns how many it moved and how many
// it made. Running it twice in a day is safe: the second run moves nothing new
// and makes no duplicate copy.
func (s *Store) Morning(ctx context.Context, u User, asOf time.Time) (moved, made int, err error) {
	moved, err = s.rollTodayToInbox(ctx, u)
	if err != nil {
		return 0, 0, err
	}
	made, err = s.advanceRepeats(ctx, u, asOf)
	if err != nil {
		return moved, 0, err
	}
	return moved, made, nil
}

// rollTodayToInbox moves every task still in the today list back to the inbox,
// writing an event for each, in one transaction.
func (s *Store) rollTodayToInbox(ctx context.Context, u User) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx,
		`select `+taskCols+` from tasks where user_id=$1 and state='today' for update`, u.ID)
	if err != nil {
		return 0, err
	}
	var todays []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			rows.Close()
			return 0, err
		}
		todays = append(todays, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	for _, t := range todays {
		before := t.fields()
		after := before
		after.State = task.Inbox
		if _, err := applyFields(ctx, tx, u.ID, t.ID, after); err != nil {
			return 0, err
		}
		if err := writeEvent(ctx, tx, u.ID, t.ID, task.Moved, before, after); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(todays), nil
}

// advanceRepeats creates the copies of each active repeating task that are due
// on or before asOf. It starts from the latest copy that already exists and
// walks the rule forward, so it never leaves a gap and never makes a duplicate.
func (s *Store) advanceRepeats(ctx context.Context, u User, asOf time.Time) (int, error) {
	rows, err := s.pool.Query(ctx,
		`select id, rule, starts_on from repeats where user_id=$1 and ended_at is null order by id`, u.ID)
	if err != nil {
		return 0, err
	}
	type rep struct {
		id       int64
		rule     string
		startsOn time.Time
	}
	var reps []rep
	for rows.Next() {
		var r rep
		if err := rows.Scan(&r.id, &r.rule, &r.startsOn); err != nil {
			rows.Close()
			return 0, err
		}
		reps = append(reps, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	asOfDay := time.Date(asOf.Year(), asOf.Month(), asOf.Day(), 0, 0, 0, 0, time.UTC)
	made := 0
	for _, r := range reps {
		var title, dueStr, dueTime string
		err := s.pool.QueryRow(ctx,
			`select title, coalesce(to_char(due_on,'YYYY-MM-DD'),''), due_time
			   from tasks where repeat_id=$1 order by due_on desc nulls last, id desc limit 1`, r.id).
			Scan(&title, &dueStr, &dueTime)
		if err != nil || dueStr == "" {
			// No instance to anchor to, or no stored due date; skip this one.
			continue
		}
		last, err := repeat.ParseDate(dueStr)
		if err != nil {
			continue
		}
		for i := 0; i < maxCatchUp; i++ {
			next, err := repeat.NextDate(r.rule, r.startsOn, last)
			if err != nil || next.After(asOfDay) {
				break
			}
			created, err := s.EnsureRepeatInstance(ctx, u, r.id, title, repeat.FormatDate(next), dueTime)
			if err != nil {
				return made, err
			}
			if created {
				made++
			}
			last = next
		}
	}
	return made, nil
}

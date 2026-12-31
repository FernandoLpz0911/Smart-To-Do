package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/FernandoLpz0911/smart-to-do/internal/parse"
	"github.com/FernandoLpz0911/smart-to-do/internal/repeat"
	"github.com/FernandoLpz0911/smart-to-do/internal/task"
	"github.com/jackc/pgx/v5"
)

// Task is one to-do item as it leaves the store.
type Task struct {
	ID        int64      `json:"id"`
	UserID    int64      `json:"-"`
	Title     string     `json:"title"`
	State     task.State `json:"state"`
	PlanWhen  string     `json:"plan_when,omitempty"`
	DueOn     string     `json:"due_on,omitempty"`
	DueTime   string     `json:"due_time,omitempty"`
	RepeatID  *int64     `json:"repeat_id,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

func (t Task) fields() task.Fields {
	return task.Fields{
		Title:    t.Title,
		State:    t.State,
		PlanWhen: t.PlanWhen,
		DueOn:    t.DueOn,
		DueTime:  t.DueTime,
	}
}

const taskCols = `id, user_id, title, state, plan_when, coalesce(to_char(due_on,'YYYY-MM-DD'),''), due_time, repeat_id, created_at`

type scanner interface {
	Scan(dest ...any) error
}

func scanTask(row scanner) (Task, error) {
	var t Task
	err := row.Scan(&t.ID, &t.UserID, &t.Title, &t.State, &t.PlanWhen, &t.DueOn, &t.DueTime, &t.RepeatID, &t.CreatedAt)
	return t, err
}

func dateArg(s string) (any, error) {
	if s == "" {
		return nil, nil
	}
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil, err
	}
	return d, nil
}

// AddTask reads one line of text into a task and saves it, with its first event,
// in one transaction. When idemKey is not empty it makes the write idempotent:
// the same key with the same text returns the first task again and makes no
// second one, and the same key with different text is refused.
func (s *Store) AddTask(ctx context.Context, u User, idemKey, text string) (Task, error) {
	now := time.Now().In(u.Location)
	res := parse.Parse(text, now, u.Location)
	if strings.TrimSpace(res.Title) == "" {
		return Task{}, ErrEmptyTitle
	}
	bodyHash := sha256.Sum256([]byte(text))
	hexHash := hex.EncodeToString(bodyHash[:])

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback(ctx)

	var repeatID *int64
	dueOn := res.DueOn
	if res.Repeat != "" {
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		first, err := repeat.NextDate(res.Repeat, today, today.AddDate(0, 0, -1))
		if err != nil {
			return Task{}, ErrBadRepeat
		}
		var rid int64
		if err := tx.QueryRow(ctx,
			`insert into repeats (user_id, rule, starts_on, time_zone) values ($1,$2,$3,$4) returning id`,
			u.ID, res.Repeat, today, u.Location.String()).Scan(&rid); err != nil {
			return Task{}, err
		}
		repeatID = &rid
		dueOn = repeat.FormatDate(first)
	}

	due, err := dateArg(dueOn)
	if err != nil {
		return Task{}, err
	}
	created, err := scanTask(tx.QueryRow(ctx,
		`insert into tasks (user_id, title, state, plan_when, due_on, due_time, repeat_id)
		 values ($1,$2,'inbox','',$3,$4,$5) returning `+taskCols,
		u.ID, res.Title, due, res.DueTime, repeatID))
	if err != nil {
		return Task{}, err
	}

	if err := writeEvent(ctx, tx, u.ID, created.ID, task.Created, task.Fields{}, created.fields()); err != nil {
		return Task{}, err
	}

	if idemKey != "" {
		body, _ := json.Marshal(created)
		_, err := tx.Exec(ctx,
			`insert into request_keys (user_id, key, body_hash, response) values ($1,$2,$3,$4)`,
			u.ID, idemKey, hexHash, body)
		if isUnique(err) {
			// Another request with this key won the race, or this is a retry.
			tx.Rollback(ctx)
			return s.replay(ctx, u.ID, idemKey, hexHash)
		}
		if err != nil {
			return Task{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		if isUnique(err) {
			return s.replay(ctx, u.ID, idemKey, hexHash)
		}
		return Task{}, err
	}
	return created, nil
}

// replay returns the task stored under a request key, refusing a key that was
// used with a different body.
func (s *Store) replay(ctx context.Context, userID int64, key, hexHash string) (Task, error) {
	var storedHash string
	var body []byte
	err := s.pool.QueryRow(ctx,
		`select body_hash, response from request_keys where user_id=$1 and key=$2`, userID, key).
		Scan(&storedHash, &body)
	if err != nil {
		return Task{}, err
	}
	if storedHash != hexHash {
		return Task{}, ErrKeyReused
	}
	var t Task
	if err := json.Unmarshal(body, &t); err != nil {
		return Task{}, err
	}
	return t, nil
}

// Today returns up to three tasks in the today list and how many other tasks
// are waiting to be done.
func (s *Store) Today(ctx context.Context, u User) ([]Task, int, error) {
	rows, err := s.pool.Query(ctx,
		`select `+taskCols+` from tasks
		  where user_id=$1 and state='today'
		  order by created_at, id limit 3`, u.ID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var shown []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, 0, err
		}
		shown = append(shown, t)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	var todayTotal, side int
	if err := s.pool.QueryRow(ctx,
		`select count(*) filter (where state='today'),
		        count(*) filter (where state in ('inbox','later'))
		   from tasks where user_id=$1`, u.ID).Scan(&todayTotal, &side); err != nil {
		return nil, 0, err
	}
	waiting := side
	if todayTotal > len(shown) {
		waiting += todayTotal - len(shown)
	}
	return shown, waiting, nil
}

// Patch renames a task, moves it to another state, or both, and records the
// change as an event. Moving a task into the today list obeys the limit of
// three.
func (s *Store) Patch(ctx context.Context, u User, id int64, newTitle, newState *string) (Task, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback(ctx)

	current, err := scanTask(tx.QueryRow(ctx,
		`select `+taskCols+` from tasks where id=$1 and user_id=$2 for update`, id, u.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, err
	}

	before := current.fields()
	after := before
	if newTitle != nil {
		after.Title = strings.TrimSpace(*newTitle)
		if after.Title == "" {
			return Task{}, ErrEmptyTitle
		}
	}
	if newState != nil {
		next := task.State(*newState)
		var todayCount int
		if err := tx.QueryRow(ctx,
			`select count(*) from tasks where user_id=$1 and state='today' and id<>$2`, u.ID, id).
			Scan(&todayCount); err != nil {
			return Task{}, err
		}
		moved, err := task.MoveTo(after, next, todayCount)
		if err != nil {
			return Task{}, err
		}
		after = moved
	}

	saved, err := applyFields(ctx, tx, u.ID, id, after)
	if err != nil {
		return Task{}, err
	}
	if err := writeEvent(ctx, tx, u.ID, id, task.Classify(before, after), before, after); err != nil {
		return Task{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Task{}, err
	}
	return saved, nil
}

// Undo reverses the last change the user made, writing a new event for the
// reversal. It refuses when the task has changed since that action.
func (s *Store) Undo(ctx context.Context, u User) (Task, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback(ctx)

	var taskID int64
	var beforeJSON, afterJSON []byte
	err = tx.QueryRow(ctx,
		`select task_id, before, after from events where user_id=$1 order by id desc limit 1`, u.ID).
		Scan(&taskID, &beforeJSON, &afterJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, ErrNothingToUndo
	}
	if err != nil {
		return Task{}, err
	}
	var before, after task.Fields
	if err := json.Unmarshal(beforeJSON, &before); err != nil {
		return Task{}, err
	}
	if err := json.Unmarshal(afterJSON, &after); err != nil {
		return Task{}, err
	}

	current, err := scanTask(tx.QueryRow(ctx,
		`select `+taskCols+` from tasks where id=$1 and user_id=$2 for update`, taskID, u.ID))
	if err != nil {
		return Task{}, err
	}

	restored, err := task.Undo(task.Event{Before: before, After: after}, current.fields())
	if err != nil {
		return Task{}, err
	}
	saved, err := applyFields(ctx, tx, u.ID, taskID, restored)
	if err != nil {
		return Task{}, err
	}
	if err := writeEvent(ctx, tx, u.ID, taskID, task.Undone, current.fields(), restored); err != nil {
		return Task{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Task{}, err
	}
	return saved, nil
}

// EnsureRepeatInstance makes the copy of a repeating task for one day. It is
// safe to run twice: the unique index on (repeat_id, due_on) means the second
// run changes nothing and reports that it made nothing.
func (s *Store) EnsureRepeatInstance(ctx context.Context, u User, repeatID int64, title, dueOn, dueTime string) (bool, error) {
	due, err := dateArg(dueOn)
	if err != nil {
		return false, err
	}
	tag, err := s.pool.Exec(ctx,
		`insert into tasks (user_id, title, state, due_on, due_time, repeat_id)
		 values ($1,$2,'inbox',$3,$4,$5)
		 on conflict (repeat_id, due_on) where repeat_id is not null do nothing`,
		u.ID, title, due, dueTime, repeatID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// Export returns every task and every event for the user.
func (s *Store) Export(ctx context.Context, u User) (map[string]any, error) {
	rows, err := s.pool.Query(ctx,
		`select `+taskCols+` from tasks where user_id=$1 order by id`, u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := []Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{"tasks": tasks}, nil
}

func applyFields(ctx context.Context, tx pgx.Tx, userID, id int64, f task.Fields) (Task, error) {
	due, err := dateArg(f.DueOn)
	if err != nil {
		return Task{}, err
	}
	return scanTask(tx.QueryRow(ctx,
		`update tasks set title=$1, state=$2, plan_when=$3, due_on=$4, due_time=$5
		  where id=$6 and user_id=$7 returning `+taskCols,
		f.Title, f.State, f.PlanWhen, due, f.DueTime, id, userID))
}

func writeEvent(ctx context.Context, tx pgx.Tx, userID, taskID int64, kind task.Kind, before, after task.Fields) error {
	b, err := json.Marshal(before)
	if err != nil {
		return err
	}
	a, err := json.Marshal(after)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx,
		`insert into events (user_id, task_id, kind, before, after) values ($1,$2,$3,$4,$5)`,
		userID, taskID, string(kind), b, a)
	return err
}

package store

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/FernandoLpz0911/smart-to-do/internal/repeat"
	"github.com/FernandoLpz0911/smart-to-do/internal/task"
	"github.com/FernandoLpz0911/smart-to-do/migrations"
)

var testDB *Store

func TestMain(m *testing.M) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		// No database to talk to, so the integration tests are skipped. The
		// pure packages are tested on their own.
		os.Exit(0)
	}
	ctx := context.Background()
	db, err := Open(ctx, url)
	if err != nil {
		panic(err)
	}
	if err := db.Migrate(ctx, migrations.FS); err != nil {
		panic(err)
	}
	testDB = db
	os.Exit(m.Run())
}

// freshUser makes a user with an email no other test uses.
func freshUser(t *testing.T) User {
	t.Helper()
	ctx := context.Background()
	email := "u" + time.Now().Format("150405.000000000") + "@test.local"
	if _, err := testDB.Signup(ctx, email, "password123", "America/Chicago"); err != nil {
		t.Fatal(err)
	}
	token, err := testDB.Login(ctx, email, "password123")
	if err != nil {
		t.Fatal(err)
	}
	u, err := testDB.UserByToken(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestSignupLoginAndSession(t *testing.T) {
	ctx := context.Background()
	email := "dup" + time.Now().Format("150405.000000000") + "@test.local"
	if _, err := testDB.Signup(ctx, email, "password123", "UTC"); err != nil {
		t.Fatal(err)
	}
	if _, err := testDB.Signup(ctx, email, "password123", "UTC"); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("second signup want ErrEmailTaken, got %v", err)
	}
	if _, err := testDB.Login(ctx, email, "wrong"); !errors.Is(err, ErrBadLogin) {
		t.Fatalf("bad password want ErrBadLogin, got %v", err)
	}
}

func TestAddAndToday(t *testing.T) {
	ctx := context.Background()
	u := freshUser(t)

	added, err := testDB.AddTask(ctx, u, "k1", "buy milk")
	if err != nil {
		t.Fatal(err)
	}
	if added.State != task.Inbox || added.Title != "buy milk" {
		t.Fatalf("got %+v", added)
	}

	tasks, waiting, err := testDB.Today(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 0 || waiting != 1 {
		t.Fatalf("inbox task should wait, not show: tasks=%d waiting=%d", len(tasks), waiting)
	}

	moved := "today"
	if _, err := testDB.Patch(ctx, u, added.ID, nil, &moved); err != nil {
		t.Fatal(err)
	}
	tasks, waiting, err = testDB.Today(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || waiting != 0 {
		t.Fatalf("after move: tasks=%d waiting=%d", len(tasks), waiting)
	}
}

func TestIdempotentAddReturnsSameTask(t *testing.T) {
	ctx := context.Background()
	u := freshUser(t)

	first, err := testDB.AddTask(ctx, u, "same-key", "pay rent")
	if err != nil {
		t.Fatal(err)
	}
	second, err := testDB.AddTask(ctx, u, "same-key", "pay rent")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID {
		t.Fatalf("same key made two tasks: %d and %d", first.ID, second.ID)
	}
	if n := countTasks(t, u); n != 1 {
		t.Fatalf("want one task, got %d", n)
	}
}

func TestIdempotentAddUnderConcurrency(t *testing.T) {
	ctx := context.Background()
	u := freshUser(t)

	const n = 10
	var wg sync.WaitGroup
	ids := make([]int64, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tk, err := testDB.AddTask(ctx, u, "race-key", "call the bank")
			ids[i] = tk.ID
			errs[i] = err
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("request %d failed: %v", i, err)
		}
	}
	for i := 1; i < n; i++ {
		if ids[i] != ids[0] {
			t.Fatalf("requests disagreed on the task: %d vs %d", ids[0], ids[i])
		}
	}
	if got := countTasks(t, u); got != 1 {
		t.Fatalf("ten requests made %d tasks, want 1", got)
	}
}

func TestIdempotentKeyReuseDifferentBody(t *testing.T) {
	ctx := context.Background()
	u := freshUser(t)
	if _, err := testDB.AddTask(ctx, u, "reuse", "task one"); err != nil {
		t.Fatal(err)
	}
	if _, err := testDB.AddTask(ctx, u, "reuse", "task two"); !errors.Is(err, ErrKeyReused) {
		t.Fatalf("want ErrKeyReused, got %v", err)
	}
}

func TestTodayLimit(t *testing.T) {
	ctx := context.Background()
	u := freshUser(t)
	today := "today"
	var ids []int64
	for i := 0; i < 4; i++ {
		tk, err := testDB.AddTask(ctx, u, key(i), "job")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tk.ID)
	}
	for i := 0; i < 3; i++ {
		if _, err := testDB.Patch(ctx, u, ids[i], nil, &today); err != nil {
			t.Fatalf("moving task %d to today should work: %v", i, err)
		}
	}
	if _, err := testDB.Patch(ctx, u, ids[3], nil, &today); !errors.Is(err, task.ErrTodayFull) {
		t.Fatalf("fourth move want ErrTodayFull, got %v", err)
	}
}

func TestUndoRestoresAndRefusesStale(t *testing.T) {
	ctx := context.Background()
	u := freshUser(t)
	added, err := testDB.AddTask(ctx, u, "u1", "write report")
	if err != nil {
		t.Fatal(err)
	}
	done := "done"
	if _, err := testDB.Patch(ctx, u, added.ID, nil, &done); err != nil {
		t.Fatal(err)
	}
	back, err := testDB.Undo(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if back.State != task.Inbox {
		t.Fatalf("undo should put it back to inbox, got %q", back.State)
	}
}

func TestCrossUserCannotReach(t *testing.T) {
	ctx := context.Background()
	owner := freshUser(t)
	intruder := freshUser(t)

	added, err := testDB.AddTask(ctx, owner, "o1", "secret task")
	if err != nil {
		t.Fatal(err)
	}
	done := "done"
	if _, err := testDB.Patch(ctx, intruder, added.ID, nil, &done); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user reached the task by number: %v", err)
	}
}

func TestRepeatingAddAndJobRunsTwice(t *testing.T) {
	ctx := context.Background()
	u := freshUser(t)
	added, err := testDB.AddTask(ctx, u, "r1", "pay rent every 1st")
	if err != nil {
		t.Fatal(err)
	}
	if added.RepeatID == nil {
		t.Fatal("a repeating task should have a repeat id")
	}
	if added.DueOn == "" {
		t.Fatal("a repeating task should have a first due date")
	}

	next, err := repeat.ParseDate(added.DueOn)
	if err != nil {
		t.Fatal(err)
	}
	nextDue := repeat.FormatDate(next.AddDate(0, 1, 0))

	made, err := testDB.EnsureRepeatInstance(ctx, u, *added.RepeatID, "pay rent", nextDue, "")
	if err != nil {
		t.Fatal(err)
	}
	if !made {
		t.Fatal("first run should make the copy")
	}
	made, err = testDB.EnsureRepeatInstance(ctx, u, *added.RepeatID, "pay rent", nextDue, "")
	if err != nil {
		t.Fatal(err)
	}
	if made {
		t.Fatal("second run should make nothing")
	}
}

func TestBoardSplitsByState(t *testing.T) {
	ctx := context.Background()
	u := freshUser(t)

	a, _ := testDB.AddTask(ctx, u, "b1", "first")
	b, _ := testDB.AddTask(ctx, u, "b2", "second")
	testDB.AddTask(ctx, u, "b3", "third")

	today := "today"
	later := "later"
	if _, err := testDB.Patch(ctx, u, a.ID, nil, &today); err != nil {
		t.Fatal(err)
	}
	if _, err := testDB.Patch(ctx, u, b.ID, nil, &later); err != nil {
		t.Fatal(err)
	}

	board, err := testDB.Board(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if len(board.Today) != 1 || len(board.Later) != 1 || len(board.Inbox) != 1 {
		t.Fatalf("board split wrong: today=%d later=%d inbox=%d",
			len(board.Today), len(board.Later), len(board.Inbox))
	}
	if board.Today[0].Title != "first" || board.Inbox[0].Title != "third" {
		t.Fatalf("board content wrong: %+v", board)
	}
}

func TestBoardHidesDone(t *testing.T) {
	ctx := context.Background()
	u := freshUser(t)
	done, _ := testDB.AddTask(ctx, u, "d1", "finish me")
	state := "done"
	if _, err := testDB.Patch(ctx, u, done.ID, nil, &state); err != nil {
		t.Fatal(err)
	}
	board, err := testDB.Board(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if len(board.Today)+len(board.Inbox)+len(board.Later) != 0 {
		t.Fatalf("a done task should not be on the board: %+v", board)
	}
}

func countTasks(t *testing.T, u User) int {
	t.Helper()
	var n int
	if err := testDB.pool.QueryRow(context.Background(),
		`select count(*) from tasks where user_id=$1`, u.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func key(i int) string {
	return "k-" + time.Now().Format("150405.000000000") + "-" + string(rune('a'+i))
}

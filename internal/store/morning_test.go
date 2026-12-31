package store

import (
	"context"
	"testing"
	"time"

	"github.com/FernandoLpz0911/smart-to-do/internal/repeat"
)

func TestMorningRollsTodayToInbox(t *testing.T) {
	ctx := context.Background()
	u := freshUser(t)

	added, err := testDB.AddTask(ctx, u, "m1", "finish the slides")
	if err != nil {
		t.Fatal(err)
	}
	today := "today"
	if _, err := testDB.Patch(ctx, u, added.ID, nil, &today); err != nil {
		t.Fatal(err)
	}

	moved, _, err := testDB.Morning(ctx, u, time.Now().In(u.Location))
	if err != nil {
		t.Fatal(err)
	}
	if moved != 1 {
		t.Fatalf("want one task moved, got %d", moved)
	}

	board, err := testDB.Board(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if len(board.Today) != 0 || len(board.Inbox) != 1 {
		t.Fatalf("task should be back in the inbox: today=%d inbox=%d", len(board.Today), len(board.Inbox))
	}

	// A second run the same day moves nothing new.
	moved, _, err = testDB.Morning(ctx, u, time.Now().In(u.Location))
	if err != nil {
		t.Fatal(err)
	}
	if moved != 0 {
		t.Fatalf("second run should move nothing, moved %d", moved)
	}
}

func TestMorningAdvancesRepeats(t *testing.T) {
	ctx := context.Background()
	u := freshUser(t)

	added, err := testDB.AddTask(ctx, u, "r1", "pay rent every 1st")
	if err != nil {
		t.Fatal(err)
	}
	if added.RepeatID == nil || added.DueOn == "" {
		t.Fatal("expected a repeating task with a first due date")
	}
	first, err := repeat.ParseDate(added.DueOn)
	if err != nil {
		t.Fatal(err)
	}

	// As of three months past the first copy, the job should fill in the
	// months between.
	asOf := first.AddDate(0, 3, 2)
	_, made, err := testDB.Morning(ctx, u, asOf)
	if err != nil {
		t.Fatal(err)
	}
	if made != 3 {
		t.Fatalf("want three copies made, got %d", made)
	}

	// Running again as of the same day makes no duplicates.
	_, made, err = testDB.Morning(ctx, u, asOf)
	if err != nil {
		t.Fatal(err)
	}
	if made != 0 {
		t.Fatalf("second run should make nothing, made %d", made)
	}

	// Every copy sits on the first of a month.
	rows, err := testDB.pool.Query(ctx,
		`select to_char(due_on,'YYYY-MM-DD') from tasks where user_id=$1 and repeat_id=$2 order by due_on`,
		u.ID, *added.RepeatID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var count int
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		day, _ := repeat.ParseDate(d)
		if day.Day() != 1 {
			t.Fatalf("copy %s is not on the first", d)
		}
		count++
	}
	if count != 4 {
		t.Fatalf("want four copies in all (first plus three), got %d", count)
	}
}

func TestMorningLeavesOtherStatesAlone(t *testing.T) {
	ctx := context.Background()
	u := freshUser(t)
	added, _ := testDB.AddTask(ctx, u, "l1", "someday thing")
	later := "later"
	if _, err := testDB.Patch(ctx, u, added.ID, nil, &later); err != nil {
		t.Fatal(err)
	}
	moved, _, err := testDB.Morning(ctx, u, time.Now().In(u.Location))
	if err != nil {
		t.Fatal(err)
	}
	if moved != 0 {
		t.Fatalf("a later task should not be rolled, moved %d", moved)
	}
	board, _ := testDB.Board(ctx, u)
	if len(board.Later) != 1 {
		t.Fatalf("later task went missing: %+v", board)
	}
}

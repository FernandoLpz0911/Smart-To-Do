package store

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/FernandoLpz0911/smart-to-do/migrations"
	"github.com/jackc/pgx/v5"
)

// SeedDemo truncates every table, so it runs against its own throwaway database,
// never the shared one the other tests (and the api package, in parallel) use.
func TestSeedDemo(t *testing.T) {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("no TEST_DATABASE_URL")
	}
	ctx := context.Background()
	const name = "seeddemo_test"

	admin := withDatabase(base, "postgres")
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "drop database if exists "+name+" with (force)"); err != nil {
		t.Fatalf("drop: %v", err)
	}
	if _, err := conn.Exec(ctx, "create database "+name); err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(ctx, admin)
		if err == nil {
			c.Exec(ctx, "drop database if exists "+name+" with (force)")
			c.Close(ctx)
		}
	})

	db, err := Open(ctx, withDatabase(base, name))
	if err != nil {
		t.Fatalf("open temp db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	countTasks := func() int {
		token, err := db.Login(ctx, "demo@example.test", "demopass123")
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		u, err := db.UserByToken(ctx, token)
		if err != nil {
			t.Fatalf("user: %v", err)
		}
		board, err := db.Board(ctx, u)
		if err != nil {
			t.Fatalf("board: %v", err)
		}
		return len(board.Today) + len(board.Inbox) + len(board.Later)
	}

	if err := db.SeedDemo(ctx, "demo@example.test", "demopass123", "America/Chicago"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if got := countTasks(); got != len(demoTasks) {
		t.Fatalf("after seed: %d tasks, want %d", got, len(demoTasks))
	}

	// A second seed wipes the first and starts clean: the count does not double.
	if err := db.SeedDemo(ctx, "demo@example.test", "demopass123", "America/Chicago"); err != nil {
		t.Fatalf("reseed: %v", err)
	}
	if got := countTasks(); got != len(demoTasks) {
		t.Fatalf("after reseed: %d tasks, want %d", got, len(demoTasks))
	}
}

// withDatabase swaps the database name in a postgres URL, keeping the query.
func withDatabase(url, name string) string {
	q := ""
	if i := strings.Index(url, "?"); i >= 0 {
		q, url = url[i:], url[:i]
	}
	if i := strings.LastIndex(url, "/"); i >= 0 {
		url = url[:i+1] + name
	}
	return url + q
}

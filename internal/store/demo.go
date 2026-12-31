package store

import (
	"context"
	"fmt"
	"time"
)

// demoTasks are the lines a fresh demo account is seeded with. They show off the
// parser: a plain task, a dated one, a timed one, and two repeats.
var demoTasks = []string{
	"Email the landlord about the lease tomorrow 9am",
	"Buy groceries",
	"Call the dentist to book a cleaning",
	"Stand-up every weekday 9am",
	"Pay rent every 1st",
	"Water the plants every day",
}

// SeedDemo wipes every table and recreates one demo account with the sample
// tasks. It is how the hosted demo stays fresh: a nightly call clears whatever
// visitors signed up and typed, so the database never grows without bound and
// the demo always opens on the same tidy board. It is only ever called when the
// server runs with DEMO=1.
func (s *Store) SeedDemo(ctx context.Context, email, password, timeZone string) error {
	if _, err := s.pool.Exec(ctx,
		`truncate sessions, events, request_keys, tasks, repeats, users restart identity cascade`); err != nil {
		return fmt.Errorf("clear demo data: %w", err)
	}
	if timeZone == "" {
		timeZone = "UTC"
	}
	id, err := s.Signup(ctx, email, password, timeZone)
	if err != nil {
		return fmt.Errorf("create demo user: %w", err)
	}
	loc, err := time.LoadLocation(timeZone)
	if err != nil {
		loc = time.UTC
	}
	u := User{ID: id, Location: loc}
	for i, text := range demoTasks {
		if _, err := s.AddTask(ctx, u, fmt.Sprintf("seed-%d", i), text); err != nil {
			return fmt.Errorf("seed task %q: %w", text, err)
		}
	}
	return nil
}

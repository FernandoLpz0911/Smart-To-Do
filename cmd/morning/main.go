// Command morning runs the once-a-day work for every user: it drops the tasks
// left in today back to the inbox and creates the repeating tasks that have come
// due. Run it from a scheduler once an hour; each user is handled only when it
// is early in their own day, so it is safe to run every hour.
package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/FernandoLpz0911/smart-to-do/internal/store"
)

func main() {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		log.Fatal("set DATABASE_URL")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, url)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer db.Close()

	users, err := db.AllUsers(ctx)
	if err != nil {
		log.Fatalf("list users: %v", err)
	}

	// "force" runs every user regardless of their local hour, for a manual run
	// or a test. Without it, a user is handled only in the first hour of their
	// day, so an hourly schedule touches each user once.
	force := os.Getenv("FORCE") != ""

	var movedAll, madeAll, ran int
	for _, u := range users {
		now := time.Now().In(u.Location)
		if !force && now.Hour() != 0 {
			continue
		}
		moved, made, err := db.Morning(ctx, u, now)
		if err != nil {
			log.Printf("user %d: %v", u.ID, err)
			continue
		}
		ran++
		movedAll += moved
		madeAll += made
	}
	log.Printf("morning run: %d users, %d tasks returned to the inbox, %d repeat copies made", ran, movedAll, madeAll)
}

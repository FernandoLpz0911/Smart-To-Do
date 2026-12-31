package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/FernandoLpz0911/smart-to-do/internal/api"
	"github.com/FernandoLpz0911/smart-to-do/internal/store"
	"github.com/FernandoLpz0911/smart-to-do/migrations"
	"github.com/FernandoLpz0911/smart-to-do/web"
)

func main() {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		log.Fatal("set DATABASE_URL")
	}
	addr := os.Getenv("ADDR")
	if addr == "" {
		// Hosts such as Render give the port in PORT and expect the app on it.
		if port := os.Getenv("PORT"); port != "" {
			addr = ":" + port
		} else {
			addr = ":8080"
		}
	}

	ctx := context.Background()
	db, err := store.Open(ctx, url)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer db.Close()

	if err := db.Migrate(ctx, migrations.FS); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	if os.Getenv("DEMO") == "1" {
		email, password, tz := demoSettings()
		if err := db.SeedDemo(ctx, email, password, tz); err != nil {
			log.Fatalf("seed demo: %v", err)
		}
		log.Printf("demo seeded; it resets nightly at midnight %s", tz)
		go resetDemoNightly(ctx, db, email, password, tz)
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           api.New(db, web.FS),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("listening on %s", addr)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}

func demoSettings() (email, password, tz string) {
	email = os.Getenv("DEMO_EMAIL")
	if email == "" {
		email = "demo@smart-to-do.app"
	}
	password = os.Getenv("DEMO_PASSWORD")
	if password == "" {
		password = "demopass123"
	}
	tz = os.Getenv("DEMO_TZ")
	if tz == "" {
		tz = "UTC"
	}
	return email, password, tz
}

// resetDemoNightly wipes and reseeds the demo at the next midnight, then every
// day after, so a day of visitor signups and edits never piles up. It needs no
// external scheduler, which a free host does not give you.
func resetDemoNightly(ctx context.Context, db *store.Store, email, password, tz string) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	for {
		now := time.Now().In(loc)
		next := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			if err := db.SeedDemo(ctx, email, password, tz); err != nil {
				log.Printf("nightly demo reset failed: %v", err)
			} else {
				log.Printf("demo reset for %s", next.Format("2006-01-02"))
			}
		}
	}
}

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
		addr = ":8080"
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

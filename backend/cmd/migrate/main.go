// Command migrate applies every pending database migration to DATABASE_URL and exits. The
// migrations are embedded in the binary (package db), so the production image needs neither
// the goose CLI nor the source tree; docker-compose.prod.yml runs it before the backend starts.
// In development `make migrate` (the goose CLI) does the same job.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	dbfiles "github.com/Pascal-Adrian/bidding.md/backend/db"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(); err != nil {
		logger.Error("migrations failed", "err", err)
		os.Exit(1)
	}
	logger.Info("migrations applied")
}

func run() error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return db.Migrate(ctx, url, dbfiles.Migrations())
}

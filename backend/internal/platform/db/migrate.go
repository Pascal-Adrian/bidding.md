package db

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver for database/sql, which goose needs
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// Migrate applies every pending goose migration in fsys (the .sql files of db/migrations) to
// the database at databaseURL. It is safe to call from several processes at once: a Postgres
// advisory lock makes them take turns, and the ones that come later find nothing to do.
//
// Tests call it from TestMain so a fresh database (CI) gets the schema; `make migrate`
// (the goose CLI) does the same for the dev database.
func Migrate(ctx context.Context, databaseURL string, fsys fs.FS) error {
	sqlDB, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("db: migrate: open: %w", err)
	}
	defer sqlDB.Close()

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("db: migrate: locker: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, fsys, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("db: migrate: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("db: migrate: up: %w", err)
	}
	return nil
}

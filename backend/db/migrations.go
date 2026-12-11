// Package db holds the SQL the backend runs on: goose migrations (migrations/) and sqlc
// queries (queries/). It embeds the migrations, so a binary can apply them without the goose
// CLI or the source tree (cmd/migrate in the production image).
package db

import (
	"embed"
	"io/fs"
)

//go:embed migrations/*.sql
var files embed.FS

// Migrations returns the goose migration files (00001_init.sql, …) at the root of the FS, as
// platform/db.Migrate expects them.
func Migrations() fs.FS {
	sub, err := fs.Sub(files, "migrations")
	if err != nil {
		panic(err) // only if the constant path above is invalid, which the compiler would catch first
	}
	return sub
}

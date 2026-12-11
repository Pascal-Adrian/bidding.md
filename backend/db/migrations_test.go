package db

import (
	"io/fs"
	"os"
	"testing"
)

// The embedded set must be exactly the files in db/migrations, so the production image applies
// the same schema as `make migrate`.
func TestMigrationsEmbedsEveryFile(t *testing.T) {
	onDisk, err := fs.Glob(os.DirFS("migrations"), "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := fs.Glob(Migrations(), "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	if len(onDisk) == 0 {
		t.Fatal("no migrations found on disk")
	}
	if len(embedded) != len(onDisk) {
		t.Fatalf("embedded %d migrations, %d on disk", len(embedded), len(onDisk))
	}
	for i := range onDisk {
		if embedded[i] != onDisk[i] {
			t.Errorf("migration %d: embedded %q, on disk %q", i, embedded[i], onDisk[i])
		}
	}
}

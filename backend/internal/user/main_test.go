package user

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db"
)

// TestMain brings the test database up to the latest migration before any test runs, so CI's
// empty Postgres service gets the schema. Without DATABASE_URL it does nothing and the
// repository tests skip themselves (see newTestRepo).
func TestMain(m *testing.M) {
	if url := os.Getenv("DATABASE_URL"); url != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err := db.Migrate(ctx, url, os.DirFS("../../db/migrations")) // path from this package's directory
		cancel()
		if err != nil {
			fmt.Fprintln(os.Stderr, "TestMain:", err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

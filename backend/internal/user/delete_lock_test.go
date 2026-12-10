package user

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestDeleteAccountWaitsForALockedWrite commits for real (on a pool, not inside a rolled-back
// transaction): a write that holds the user's row FOR SHARE, as a bid (LockBidder) or a listing
// submit (LockSeller) does, and creates an obligation makes a deletion started meanwhile wait;
// the deletion then counts the obligation and refuses. The obligation is an approved listing
// without an auction yet: unlike one in review, no other package's test lists it (catalog's
// review queue reads every pending listing; search hides approved ones in its own transaction).
func TestDeleteAccountWaitsForALockedWrite(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres lock test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo := NewPostgresRepository(pool)

	email := fmt.Sprintf("delete-lock-%s@example.md", strings.ToLower(rand.Text()))
	u, err := repo.CreateUser(ctx, email, "hash")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // registered after pool.Close, so it runs before it
		_, _ = pool.Exec(ctx, `DELETE FROM listings WHERE seller_id = $1`, u.ID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, u.ID)
	})
	var listingID string
	if err := pool.QueryRow(ctx, `INSERT INTO listings (seller_id, category_id, type, title, status, start_price_minor)
		VALUES ($1, (SELECT id FROM categories WHERE slug = 'sedan'), 'english_auction', 'Car', 'draft', 100000)
		RETURNING id::text`, u.ID).Scan(&listingID); err != nil {
		t.Fatal(err)
	}

	// The write: lock the user as LockSeller does, then create the obligation.
	submit, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = submit.Rollback(ctx) }()
	var active bool
	if err := submit.QueryRow(ctx, `SELECT deleted_at IS NULL FROM users WHERE id = $1 FOR SHARE`, u.ID).Scan(&active); err != nil || !active {
		t.Fatalf("lock seller = %v, %v", active, err)
	}
	if _, err := submit.Exec(ctx, `UPDATE listings SET status = 'approved', submitted_at = now(), reviewed_at = now() WHERE id = $1`, listingID); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := repo.DeleteAccount(ctx, u.ID, time.Now())
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("DeleteAccount didn't wait for the locked write: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := submit.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	err = <-done
	var oerr *ObligationsError
	if !errors.As(err, &oerr) || oerr.Listings != 1 {
		t.Fatalf("DeleteAccount after the write = %v, want *ObligationsError with 1 listing", err)
	}
	if _, err := repo.UserByEmail(ctx, email); err != nil {
		t.Errorf("the account was deleted anyway: %v", err)
	}
}

package catalog

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// testPhoto is a photo row for repository tests; no file is stored.
func testPhoto(listingID string, n int) Photo {
	return Photo{ListingID: listingID, Key: fmt.Sprintf("listings/%s/%d.jpg", listingID, n), ContentType: "image/jpeg", Width: 640, Height: 480, SizeBytes: 1}
}

// TestPhotoWritesNeedAnEditableListing calls the repository directly, as a request that passed
// the service's checks just before the listing was submitted would: every photo write is
// refused once the listing is in review.
func TestPhotoWritesNeedAnEditableListing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.newListing(t, f.seller).Core().ID
	seller := f.seller.UserID

	var photos []Photo
	for i := range MinPhotos {
		p, err := f.repo.CreatePhoto(ctx, seller, MaxPhotos, testPhoto(id, i))
		if err != nil {
			t.Fatalf("CreatePhoto %d: %v", i, err)
		}
		photos = append(photos, p)
	}
	if _, err := f.repo.CreatePhoto(ctx, f.unverified.UserID, MaxPhotos, testPhoto(id, 99)); !errors.Is(err, ErrNotEditable) {
		t.Errorf("CreatePhoto by another seller error = %v, want ErrNotEditable", err)
	}
	if _, err := f.repo.CreatePhoto(ctx, seller, MinPhotos, testPhoto(id, 99)); !errors.Is(err, ErrTooManyPhotos) {
		t.Errorf("CreatePhoto past maxPhotos error = %v, want ErrTooManyPhotos", err)
	}
	reversed := slices.Clone(ids(photos))
	slices.Reverse(reversed)
	if err := f.repo.ReorderPhotos(ctx, id, seller, reversed[1:]); !errors.Is(err, ErrPhotosChanged) {
		t.Errorf("ReorderPhotos with a photo missing error = %v, want ErrPhotosChanged", err)
	}

	if _, err := f.repo.SubmitListing(ctx, id, seller, MinPhotos); err != nil {
		t.Fatalf("SubmitListing: %v", err)
	}
	if _, err := f.repo.CreatePhoto(ctx, seller, MaxPhotos, testPhoto(id, 99)); !errors.Is(err, ErrNotEditable) {
		t.Errorf("CreatePhoto in review error = %v, want ErrNotEditable", err)
	}
	if _, err := f.repo.DeletePhoto(ctx, id, seller, photos[0].ID); !errors.Is(err, ErrNotEditable) {
		t.Errorf("DeletePhoto in review error = %v, want ErrNotEditable", err)
	}
	if err := f.repo.ReorderPhotos(ctx, id, seller, reversed); !errors.Is(err, ErrNotEditable) {
		t.Errorf("ReorderPhotos in review error = %v, want ErrNotEditable", err)
	}
	if _, err := f.repo.DeleteListing(ctx, id, seller); !errors.Is(err, ErrNotEditable) {
		t.Errorf("DeleteListing in review error = %v, want ErrNotEditable", err)
	}
	if got, _ := f.repo.Photos(ctx, id); len(got) != MinPhotos {
		t.Errorf("photos after the refused writes = %d, want %d", len(got), MinPhotos)
	}
}

// committedListing creates a seller and a draft listing in committed rows, for tests that need
// several connections (the other tests' rolled-back transaction is one connection). It
// deletes them when the test ends.
func committedListing(t *testing.T) (pool *pgxpool.Pool, repo *PostgresRepository, sellerID, listingID string) {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres repository test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	email := fmt.Sprintf("parallel-%s@example.md", strings.ToLower(rand.Text()))
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id::text`, email).Scan(&sellerID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // registered after pool.Close, so it runs before it
		// Photo rows go with the listing (ON DELETE CASCADE).
		_, _ = pool.Exec(ctx, `DELETE FROM listings WHERE seller_id = $1`, sellerID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, sellerID)
	})
	var sedanID int32
	if err := pool.QueryRow(ctx, `SELECT id FROM categories WHERE slug = 'sedan'`).Scan(&sedanID); err != nil {
		t.Fatal(err)
	}
	repo = NewPostgresRepository(pool, money.PlaceholderRates())
	l, err := NewListing(TypeEnglishAuction, Core{SellerID: sellerID, CategoryID: sedanID, Title: "2018 Skoda Octavia"}, Prices{Start: 500000})
	if err != nil {
		t.Fatal(err)
	}
	created, err := repo.CreateListing(ctx, l)
	if err != nil {
		t.Fatal(err)
	}
	return pool, repo, sellerID, created.Core().ID
}

// TestParallelPhotoUploads adds photos to one listing from many connections at once, like the
// sell form uploading in parallel.
func TestParallelPhotoUploads(t *testing.T) {
	_, repo, sellerID, id := committedListing(t)
	ctx := context.Background()

	// More uploads than the limit: exactly maxPhotos succeed, the rest are ErrTooManyPhotos.
	const uploads, maxPhotos = 12, 8
	errs := make([]error, uploads)
	var wg sync.WaitGroup
	for i := range uploads {
		wg.Go(func() {
			_, errs[i] = repo.CreatePhoto(ctx, sellerID, maxPhotos, testPhoto(id, i))
		})
	}
	wg.Wait()

	var ok, full int
	for i, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrTooManyPhotos):
			full++
		default:
			t.Errorf("upload %d: %v", i, err)
		}
	}
	if ok != maxPhotos || full != uploads-maxPhotos {
		t.Errorf("%d uploads stored, %d refused as full; want %d and %d", ok, full, maxPhotos, uploads-maxPhotos)
	}
	photos, err := repo.Photos(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range photos {
		if p.Position != i {
			t.Errorf("photo %d has position %d; want positions 0..%d without gaps", i, p.Position, len(photos)-1)
		}
	}
}

// TestSubmitWaitsForPhotoDelete submits a listing with MinPhotos photos while another
// transaction is deleting one of them. Submit must wait for the delete and then refuse: the
// listing has too few photos.
func TestSubmitWaitsForPhotoDelete(t *testing.T) {
	pool, repo, sellerID, id := committedListing(t)
	ctx := context.Background()
	var photos []Photo
	for i := range MinPhotos {
		p, err := repo.CreatePhoto(ctx, sellerID, MaxPhotos, testPhoto(id, i))
		if err != nil {
			t.Fatal(err)
		}
		photos = append(photos, p)
	}

	// The delete, by hand so it can stay open: lock the listing and delete a photo.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) // no-op after Commit
	if _, err := tx.Exec(ctx, `SELECT id FROM listings WHERE id = $1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM listing_photos WHERE id = $1`, photos[0].ID); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := repo.SubmitListing(ctx, id, sellerID, MinPhotos)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("SubmitListing returned %v while the listing was locked; want it to wait", err)
	case <-time.After(200 * time.Millisecond): // Submit is now waiting for the lock
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	var verr ValidationError
	if err := <-done; !errors.As(err, &verr) || verr["photos"] == "" {
		t.Errorf("SubmitListing after the delete error = %v, want a photos ValidationError", err)
	}
	l, err := repo.ListingByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Core().Status; got != StatusDraft {
		t.Errorf("status = %q, want %q", got, StatusDraft)
	}
}

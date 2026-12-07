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

	"github.com/jackc/pgx/v5/pgxpool"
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

// TestParallelPhotoUploads adds photos to one listing from many connections at once, like the
// sell form uploading in parallel. It needs committed rows (the other tests' rolled-back
// transaction is one connection), so it cleans up after itself.
func TestParallelPhotoUploads(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres repository test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	var sellerID string
	email := fmt.Sprintf("parallel-%s@example.md", strings.ToLower(rand.Text()))
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id::text`, email).Scan(&sellerID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Photo rows go with the listing (ON DELETE CASCADE).
		_, _ = pool.Exec(ctx, `DELETE FROM listings WHERE seller_id = $1`, sellerID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, sellerID)
	})
	var sedanID int32
	if err := pool.QueryRow(ctx, `SELECT id FROM categories WHERE slug = 'sedan'`).Scan(&sedanID); err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresRepository(pool)
	l, err := NewListing(TypeEnglishAuction, Core{SellerID: sellerID, CategoryID: sedanID, Title: "2018 Skoda Octavia"}, Prices{Start: 500000})
	if err != nil {
		t.Fatal(err)
	}
	created, err := repo.CreateListing(ctx, l)
	if err != nil {
		t.Fatal(err)
	}
	id := created.Core().ID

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

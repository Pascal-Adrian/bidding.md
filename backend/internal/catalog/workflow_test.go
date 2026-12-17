package catalog

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/imageproc/imagetest"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/storage"
)

// recordingPublisher keeps published events for assertions.
type recordingPublisher struct {
	mu     sync.Mutex
	events []eventbus.Event
}

func (p *recordingPublisher) Publish(_ context.Context, e eventbus.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, e)
	return nil
}

// fixture is a catalog service on a rolled-back transaction, a temporary media directory, a
// verified seller, an unverified seller and an admin.
type fixture struct {
	svc        *Service
	repo       *PostgresRepository
	tx         pgx.Tx
	mediaDir   string
	bus        *recordingPublisher
	seller     auth.Identity
	unverified auth.Identity
	admin      auth.Identity
	sedanID    int32
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	tx := newTestTx(t)
	ctx := context.Background()
	newUser := func(email, role string, verified bool) auth.Identity {
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash, role, email_verified_at, phone_verified_at)
			VALUES ($1, 'x', $2, CASE WHEN $3 THEN now() END, CASE WHEN $3 THEN now() END) RETURNING id::text`,
			email, role, verified).Scan(&id)
		if err != nil {
			t.Fatalf("insert user: %v", err)
		}
		return auth.Identity{UserID: id, Role: role, Verified: verified}
	}
	var sedanID int32
	if err := tx.QueryRow(ctx, `SELECT id FROM categories WHERE slug = 'sedan'`).Scan(&sedanID); err != nil {
		t.Fatal(err)
	}
	mediaDir := t.TempDir()
	disk, err := storage.NewLocalDisk(mediaDir, "/media")
	if err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresRepository(tx, money.PlaceholderRates())
	bus := &recordingPublisher{}
	return fixture{
		svc:        NewService(repo, disk, bus, slog.New(slog.NewTextHandler(io.Discard, nil))),
		repo:       repo,
		tx:         tx,
		mediaDir:   mediaDir,
		bus:        bus,
		seller:     newUser("seller@example.md", auth.RoleUser, true),
		unverified: newUser("new@example.md", auth.RoleUser, false),
		admin:      newUser("admin@example.md", auth.RoleAdmin, true),
		sedanID:    sedanID,
	}
}

// newListing stores a draft English auction of the seller.
func (f fixture) newListing(t *testing.T, seller auth.Identity) Listing {
	t.Helper()
	l, err := NewListing(TypeEnglishAuction, Core{SellerID: seller.UserID, CategoryID: f.sedanID, Title: "2018 Skoda Octavia"}, Prices{Start: 500000})
	if err != nil {
		t.Fatal(err)
	}
	created, err := f.repo.CreateListing(context.Background(), l)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

// addPhotos uploads n valid photos.
func (f fixture) addPhotos(t *testing.T, listingID string, seller auth.Identity, n int) []Photo {
	t.Helper()
	var photos []Photo
	for range n {
		p, err := f.svc.AddPhoto(context.Background(), listingID, seller.UserID, testJPEG(t, 640, 480))
		if err != nil {
			t.Fatalf("AddPhoto: %v", err)
		}
		photos = append(photos, p)
	}
	return photos
}

func (f fixture) fileExists(key string) bool {
	_, err := os.Stat(filepath.Join(f.mediaDir, filepath.FromSlash(key)))
	return err == nil
}

func ids(photos []Photo) []string {
	out := make([]string, len(photos))
	for i, p := range photos {
		out[i] = p.ID
	}
	return out
}

func TestListingPhotos(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	l := f.newListing(t, f.seller)
	id := l.Core().ID

	added := f.addPhotos(t, id, f.seller, 3)
	for i, p := range added {
		if p.Position != i || !f.fileExists(p.Key) || p.URL != "/media/"+p.Key || p.Width != 640 {
			t.Errorf("photo %d = %+v; want position %d, file on disk, URL, width 640", i, p, i)
		}
	}

	// A phone photo held upright, with private metadata: stored upright and without it.
	phone := imagetest.WithSegments(testJPEG(t, 640, 480), imagetest.EXIFSegment(binary.BigEndian, 6), imagetest.CommentSegment(imagetest.Secret))
	upright, err := f.svc.AddPhoto(ctx, id, f.seller.UserID, phone)
	if err != nil {
		t.Fatalf("AddPhoto(phone photo): %v", err)
	}
	stored, err := os.ReadFile(filepath.Join(f.mediaDir, filepath.FromSlash(upright.Key)))
	if err != nil {
		t.Fatal(err)
	}
	if upright.Width != 480 || upright.Height != 640 || bytes.Contains(stored, []byte(imagetest.Secret)) || upright.SizeBytes != len(stored) {
		t.Errorf("phone photo stored as %dx%d, %d bytes (file %d), metadata kept: %v; want 480x640 without metadata",
			upright.Width, upright.Height, upright.SizeBytes, len(stored), bytes.Contains(stored, []byte(imagetest.Secret)))
	}
	if err := f.svc.DeletePhoto(ctx, id, upright.ID, f.seller.UserID); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.AddPhoto(ctx, id, f.unverified.UserID, testJPEG(t, 640, 480)); !errors.Is(err, ErrNotFound) {
		t.Errorf("AddPhoto by another user error = %v, want ErrNotFound", err)
	}
	var verr ValidationError
	if _, err := f.svc.AddPhoto(ctx, id, f.seller.UserID, []byte("not an image")); !errors.As(err, &verr) {
		t.Errorf("AddPhoto(text) error = %v, want ValidationError", err)
	}

	// Reverse the order: the last photo becomes the main one.
	reversed := []string{added[2].ID, added[1].ID, added[0].ID}
	if err := f.svc.ReorderPhotos(ctx, id, f.seller.UserID, reversed); err != nil {
		t.Fatalf("ReorderPhotos: %v", err)
	}
	got, _ := f.svc.Photos(ctx, id)
	if gotIDs := ids(got); gotIDs[0] != reversed[0] || gotIDs[2] != reversed[2] {
		t.Errorf("order after reorder = %v, want %v", gotIDs, reversed)
	}
	if err := f.svc.ReorderPhotos(ctx, id, f.seller.UserID, reversed[:2]); !errors.As(err, &verr) {
		t.Errorf("ReorderPhotos with a photo missing error = %v, want ValidationError", err)
	}

	// Delete the middle photo: positions close up and the file is gone.
	if err := f.svc.DeletePhoto(ctx, id, added[1].ID, f.seller.UserID); err != nil {
		t.Fatalf("DeletePhoto: %v", err)
	}
	got, _ = f.svc.Photos(ctx, id)
	if len(got) != 2 || got[0].Position != 0 || got[1].Position != 1 || f.fileExists(added[1].Key) {
		t.Errorf("after delete: %+v, file still there: %v", got, f.fileExists(added[1].Key))
	}
	if err := f.svc.DeletePhoto(ctx, id, added[1].ID, f.seller.UserID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting a deleted photo error = %v, want ErrNotFound", err)
	}
}

func TestSubmitAndReview(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	l := f.newListing(t, f.seller)
	id := l.Core().ID
	f.addPhotos(t, id, f.seller, MinPhotos-1)

	unverifiedListing := f.newListing(t, f.unverified)
	if _, err := f.svc.Submit(ctx, unverifiedListing.Core().ID, f.unverified); !errors.Is(err, ErrVerificationRequired) {
		t.Errorf("Submit by unverified seller error = %v, want ErrVerificationRequired", err)
	}
	var verr ValidationError
	if _, err := f.svc.Submit(ctx, id, f.seller); !errors.As(err, &verr) || verr["photos"] == "" {
		t.Errorf("Submit with %d photos error = %v, want ValidationError on photos", MinPhotos-1, err)
	}

	f.addPhotos(t, id, f.seller, 1)
	submitted, err := f.svc.Submit(ctx, id, f.seller)
	if err != nil || submitted.Core().Status != StatusPendingReview {
		t.Fatalf("Submit = %v, %v; want pending_review", submitted, err)
	}

	// In review, the seller can't change anything.
	if _, err := f.svc.AddPhoto(ctx, id, f.seller.UserID, testJPEG(t, 640, 480)); !errors.Is(err, ErrNotEditable) {
		t.Errorf("AddPhoto in review error = %v, want ErrNotEditable", err)
	}
	if err := f.svc.DeleteListing(ctx, id, f.seller.UserID); !errors.Is(err, ErrNotEditable) {
		t.Errorf("DeleteListing in review error = %v, want ErrNotEditable", err)
	}

	queue, err := f.svc.ReviewQueue(ctx, "")
	if err != nil || len(queue) != 1 || queue[0].Core().ID != id {
		t.Errorf("ReviewQueue = %d listings, %v; want just %s", len(queue), err, id)
	}
	if _, err := f.svc.ReviewQueue(ctx, "sold"); !errors.As(err, &verr) {
		t.Errorf("ReviewQueue(sold) error = %v, want ValidationError", err)
	}

	approved, err := f.svc.Approve(ctx, id, f.admin.UserID, Schedule{})
	if err != nil || approved.Core().Status != StatusApproved {
		t.Fatalf("Approve = %v, %v", approved, err)
	}
	if _, err := f.svc.Approve(ctx, id, f.admin.UserID, Schedule{}); !errors.Is(err, ErrNotPendingReview) {
		t.Errorf("second Approve error = %v, want ErrNotPendingReview", err)
	}
	if _, err := f.svc.Approve(ctx, "00000000-0000-0000-0000-000000000000", f.admin.UserID, Schedule{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("Approve(unknown) error = %v, want ErrNotFound", err)
	}

	if len(f.bus.events) != 1 {
		t.Fatalf("published %d events, want 1", len(f.bus.events))
	}
	e, ok := f.bus.events[0].(ListingApproved)
	if !ok || e.ListingID != id || e.SellerID != f.seller.UserID || e.ReviewerID != f.admin.UserID || e.ApprovedAt.IsZero() {
		t.Errorf("event = %#v, want ListingApproved for %s", f.bus.events[0], id)
	}
	// The seller proposed no window, so approval stored the default one and announced it.
	sched := approved.Core().Schedule
	if want := DefaultSchedule(time.Now()); sched != want {
		t.Errorf("approved schedule = %+v, want the default %+v", sched, want)
	}
	if e.AuctionStartsAt != sched.StartsAt || e.AuctionEndsAt != sched.EndsAt {
		t.Errorf("event window = %s–%s, want %s–%s", e.AuctionStartsAt, e.AuctionEndsAt, sched.StartsAt, sched.EndsAt)
	}
}

func TestRejectAndResubmit(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.newListing(t, f.seller).Core().ID
	f.addPhotos(t, id, f.seller, MinPhotos)
	if _, err := f.svc.Submit(ctx, id, f.seller); err != nil {
		t.Fatal(err)
	}

	var verr ValidationError
	if _, err := f.svc.Reject(ctx, id, f.admin.UserID, "   "); !errors.As(err, &verr) || verr["reason"] == "" {
		t.Errorf("Reject without a reason error = %v, want ValidationError on reason", err)
	}
	rejected, err := f.svc.Reject(ctx, id, f.admin.UserID, " Photos are blurry ")
	if err != nil || rejected.Core().Status != StatusRejected || rejected.Core().RejectionReason != "Photos are blurry" {
		t.Fatalf("Reject = %+v, %v", rejected, err)
	}
	e, ok := f.bus.events[0].(ListingRejected)
	if !ok || e.Reason != "Photos are blurry" || e.SellerID != f.seller.UserID {
		t.Errorf("event = %#v, want ListingRejected with the reason", f.bus.events[0])
	}

	// Rejected = editable again; resubmitting clears the reason.
	f.addPhotos(t, id, f.seller, 1)
	again, err := f.svc.Submit(ctx, id, f.seller)
	if err != nil || again.Core().Status != StatusPendingReview || again.Core().RejectionReason != "" {
		t.Errorf("resubmit = %+v, %v; want pending_review without a reason", again, err)
	}
}

func TestDeleteListing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.newListing(t, f.seller).Core().ID
	photos := f.addPhotos(t, id, f.seller, 2)

	if err := f.svc.DeleteListing(ctx, id, f.unverified.UserID); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteListing by another user error = %v, want ErrNotFound", err)
	}
	if err := f.svc.DeleteListing(ctx, id, f.seller.UserID); err != nil {
		t.Fatalf("DeleteListing: %v", err)
	}
	if _, err := f.repo.ListingByID(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("listing still there: %v", err)
	}
	for _, p := range photos {
		if f.fileExists(p.Key) {
			t.Errorf("photo file %s still on disk", p.Key)
		}
	}
	if err := f.svc.DeleteListing(ctx, id, f.seller.UserID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second DeleteListing error = %v, want ErrNotFound", err)
	}
}

// TestPhotosByListings loads the photos of several listings in one call, each in its own order.
func TestPhotosByListings(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a, b, empty := f.newListing(t, f.seller).Core().ID, f.newListing(t, f.seller).Core().ID, f.newListing(t, f.seller).Core().ID
	addedA := f.addPhotos(t, a, f.seller, 3)
	addedB := f.addPhotos(t, b, f.seller, 2)

	got, err := f.svc.PhotosByListings(ctx, []string{a, b, empty, "not-a-uuid"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids(got[a]), ids(addedA)) || !slices.Equal(ids(got[b]), ids(addedB)) {
		t.Errorf("photos = %v / %v, want %v / %v", ids(got[a]), ids(got[b]), ids(addedA), ids(addedB))
	}
	if _, ok := got[empty]; ok || len(got) != 2 {
		t.Errorf("got entries for %d listings, want 2 (none for the listing without photos)", len(got))
	}
	if got[a][0].URL == "" {
		t.Error("photo URL is empty")
	}
}

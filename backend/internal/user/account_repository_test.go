package user

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// newAccountTestRepo is newTestRepo that also returns the transaction, to seed listings.
func newAccountTestRepo(t *testing.T) (*PostgresRepository, pgx.Tx) {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres repository test")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx); _ = conn.Close(ctx) })
	return NewPostgresRepository(tx), tx
}

func TestPostgresAccountProfileAndSessions(t *testing.T) {
	repo, _ := newAccountTestRepo(t)
	ctx := context.Background()
	now := time.Now()

	u, err := repo.CreateUser(ctx, "maria@example.md", "old-hash")
	if err != nil {
		t.Fatal(err)
	}
	if !u.Notify.Outbid || !u.Notify.Watched || !u.Notify.Results || u.Notify.News {
		t.Errorf("default switches = %+v, want all on but news", u.Notify)
	}
	got, err := repo.UpdateProfile(ctx, u.ID, "Maria", "Chișinău")
	if err != nil || got.DisplayName != "Maria" || got.City != "Chișinău" {
		t.Errorf("UpdateProfile = %+v, %v", got, err)
	}
	got, err = repo.UpdateNotificationPrefs(ctx, u.ID, NotificationPrefs{News: true})
	if err != nil || got.Notify != (NotificationPrefs{News: true}) {
		t.Errorf("UpdateNotificationPrefs = %+v, %v", got.Notify, err)
	}
	if prev, err := repo.SetAvatarKey(ctx, u.ID, "avatars/a.jpg"); err != nil || prev != "" {
		t.Errorf("first SetAvatarKey = %q, %v; want no previous", prev, err)
	}
	if prev, _ := repo.SetAvatarKey(ctx, u.ID, "avatars/b.jpg"); prev != "avatars/a.jpg" {
		t.Errorf("second SetAvatarKey previous = %q, want avatars/a.jpg", prev)
	}

	// Three devices; this one is "this".
	for _, s := range []struct{ hash, ua string }{{"this", "Firefox"}, {"phone", "Chrome Mobile"}, {"old", "Safari"}} {
		err := repo.CreateSession(ctx, Session{TokenHash: []byte(s.hash), UserID: u.ID, ExpiresAt: now.Add(time.Hour),
			Device: Device{UserAgent: s.ua, IP: "192.0.2.1"}})
		if err != nil {
			t.Fatal(err)
		}
	}
	sessions, err := repo.Sessions(ctx, u.ID, []byte("this"), now)
	if err != nil || len(sessions) != 3 || !sessions[0].Current || sessions[0].Browser != "Firefox" || sessions[0].IP != "192.0.2.1" {
		t.Fatalf("Sessions = %+v, %v; want 3, this one first", sessions, err)
	}
	var phoneID string
	for _, s := range sessions {
		if s.Browser == "Chrome Mobile" {
			phoneID = s.ID
		}
	}
	if err := repo.DeleteSessionByID(ctx, u.ID, phoneID); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteSessionByID(ctx, u.ID, phoneID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting it again = %v, want ErrNotFound", err)
	}
	if n, err := repo.DeleteOtherSessions(ctx, u.ID, []byte("this")); err != nil || n != 1 {
		t.Errorf("DeleteOtherSessions = %d, %v; want 1", n, err)
	}

	// A new password signs out every other device; this one stays.
	if err := repo.CreateSession(ctx, Session{TokenHash: []byte("other"), UserID: u.ID, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.ChangePassword(ctx, u.ID, "new-hash", []byte("this")); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UserBySession(ctx, []byte("other"), now); !errors.Is(err, ErrNotFound) {
		t.Error("another device survived the password change")
	}
	if me, err := repo.UserBySession(ctx, []byte("this"), now); err != nil || me.PasswordHash != "new-hash" {
		t.Errorf("this device after the change = %+v, %v", me, err)
	}
}

func TestPostgresAccountWatchAndDelete(t *testing.T) {
	repo, tx := newAccountTestRepo(t)
	ctx := context.Background()

	u, err := repo.CreateUser(ctx, "victor@example.md", "hash")
	if err != nil {
		t.Fatal(err)
	}
	seller, err := repo.CreateUser(ctx, "seller-acc@example.md", "hash")
	if err != nil {
		t.Fatal(err)
	}
	listing := func(status string) string {
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO listings (seller_id, category_id, type, title, status, start_price_minor)
			VALUES ($1, (SELECT id FROM categories WHERE slug = 'sedan'), 'english_auction', 'Car', $2, 100000)
			RETURNING id::text`, seller.ID, status).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	approved, draft := listing("approved"), listing("draft")

	if err := repo.Watch(ctx, u.ID, approved); err != nil {
		t.Fatal(err)
	}
	if err := repo.Watch(ctx, u.ID, approved); err != nil {
		t.Errorf("watching twice = %v, want nil", err)
	}
	for _, id := range []string{draft, "00000000-0000-0000-0000-000000000000", "nope"} {
		if err := repo.Watch(ctx, u.ID, id); !errors.Is(err, ErrNotWatchable) {
			t.Errorf("Watch(%s) = %v, want ErrNotWatchable", id, err)
		}
	}

	// The seller has a listing in progress: refused, and nothing changed.
	_, err = repo.DeleteAccount(ctx, seller.ID, time.Now())
	var oerr *ObligationsError
	if !errors.As(err, &oerr) || oerr.Listings == 0 {
		t.Errorf("deleting the seller = %v, want *ObligationsError with listings", err)
	}
	if _, err := repo.UserByEmail(ctx, "seller-acc@example.md"); err != nil {
		t.Errorf("the refused account was changed anyway: %v", err)
	}

	if _, err := repo.SetAvatarKey(ctx, u.ID, "avatars/v.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateSession(ctx, Session{TokenHash: []byte("v"), UserID: u.ID, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.ActiveUserByID(ctx, u.ID); err != nil || got.Email != "victor@example.md" {
		t.Errorf("ActiveUserByID = %q, %v", got.Email, err)
	}
	avatar, err := repo.DeleteAccount(ctx, u.ID, time.Now())
	if err != nil || avatar != "avatars/v.jpg" {
		t.Fatalf("DeleteAccount = %q, %v", avatar, err)
	}
	if _, err := repo.UserByEmail(ctx, "victor@example.md"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the deleted account is still found by its email: %v", err)
	}
	if _, err := repo.ActiveUserByID(ctx, u.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("ActiveUserByID of the deleted account: %v, want ErrNotFound", err)
	}
	if _, err := repo.UserBySession(ctx, []byte("v"), time.Now()); !errors.Is(err, ErrNotFound) {
		t.Error("the deleted account is still logged in")
	}
	var watched int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM watchlist WHERE user_id = $1`, u.ID).Scan(&watched); err != nil || watched != 0 {
		t.Errorf("watchlist rows after delete = %d, %v", watched, err)
	}
	// The email can be registered again.
	if _, err := repo.CreateUser(ctx, "victor@example.md", "hash"); err != nil {
		t.Errorf("registering the email again: %v", err)
	}
}

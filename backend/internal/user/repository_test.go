package user

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// newTestRepo returns a repository inside a transaction that is rolled back when the test
// ends, so tests never leave rows behind. It needs a migrated database: set DATABASE_URL
// (e.g. the docker-compose one after `make migrate`); without it the test is skipped.
func newTestRepo(t *testing.T) *PostgresRepository {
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
	t.Cleanup(func() {
		_ = tx.Rollback(ctx)
		_ = conn.Close(ctx)
	})
	return NewPostgresRepository(tx)
}

func TestPostgresRepositoryUsers(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	u, err := repo.CreateUser(ctx, "ana@example.md", "hash")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if u.ID == "" || u.Role != RoleUser || u.EmailVerifiedAt != nil || u.CreatedAt.IsZero() {
		t.Errorf("CreateUser returned %+v; want an ID, role user, unverified, created_at set", u)
	}

	if _, err := repo.CreateUser(ctx, "ana@example.md", "other"); !errors.Is(err, ErrEmailTaken) {
		t.Errorf("duplicate CreateUser error = %v, want ErrEmailTaken", err)
	}

	got, err := repo.UserByEmail(ctx, "ana@example.md")
	if err != nil || got.ID != u.ID || got.PasswordHash != "hash" {
		t.Errorf("UserByEmail = %+v, %v; want user %s with its hash", got, err, u.ID)
	}
	if _, err := repo.UserByEmail(ctx, "nobody@example.md"); !errors.Is(err, ErrNotFound) {
		t.Errorf("UserByEmail(unknown) error = %v, want ErrNotFound", err)
	}
}

func TestPostgresRepositorySessions(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	now := time.Now()

	u, err := repo.CreateUser(ctx, "ion@example.md", "hash")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	valid := Session{TokenHash: []byte("valid-hash"), UserID: u.ID, ExpiresAt: now.Add(time.Hour)}
	expired := Session{TokenHash: []byte("expired-hash"), UserID: u.ID, ExpiresAt: now.Add(-time.Minute)}
	for _, s := range []Session{valid, expired} {
		if err := repo.CreateSession(ctx, s); err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
	}

	tests := []struct {
		name    string
		hash    []byte
		wantErr error
	}{
		{name: "valid session", hash: valid.TokenHash},
		{name: "expired session", hash: expired.TokenHash, wantErr: ErrNotFound},
		{name: "unknown token", hash: []byte("nope"), wantErr: ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := repo.UserBySession(ctx, tt.hash, now)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("UserBySession error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && got.ID != u.ID {
				t.Errorf("UserBySession user = %s, want %s", got.ID, u.ID)
			}
		})
	}

	if n, err := repo.DeleteExpiredSessions(ctx, now); err != nil || n != 1 {
		t.Errorf("DeleteExpiredSessions = %d, %v; want 1, nil", n, err)
	}
	if err := repo.DeleteSession(ctx, valid.TokenHash); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := repo.UserBySession(ctx, valid.TokenHash, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("after DeleteSession, UserBySession error = %v, want ErrNotFound", err)
	}
	if err := repo.DeleteSession(ctx, valid.TokenHash); err != nil {
		t.Errorf("second DeleteSession error = %v, want nil", err)
	}

	// Log out everywhere: two sessions, one call.
	for _, h := range [][]byte{[]byte("a"), []byte("b")} {
		if err := repo.CreateSession(ctx, Session{TokenHash: h, UserID: u.ID, ExpiresAt: now.Add(time.Hour)}); err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
	}
	if err := repo.DeleteUserSessions(ctx, u.ID); err != nil {
		t.Fatalf("DeleteUserSessions: %v", err)
	}
	for _, h := range [][]byte{[]byte("a"), []byte("b")} {
		if _, err := repo.UserBySession(ctx, h, now); !errors.Is(err, ErrNotFound) {
			t.Errorf("session %q survived DeleteUserSessions", h)
		}
	}
}

// TestPostgresRepositorySetRole: the development hook's GrantAdmin path.
func TestPostgresRepositorySetRole(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	if _, err := repo.CreateUser(ctx, "mod@example.md", "hash"); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetRole(ctx, "mod@example.md", RoleAdmin); err != nil {
		t.Fatalf("SetRole: %v", err)
	}
	u, err := repo.UserByEmail(ctx, "mod@example.md")
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != RoleAdmin {
		t.Errorf("role = %q, want admin", u.Role)
	}
	if err := repo.SetRole(ctx, "nobody@example.md", RoleAdmin); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetRole(unknown) = %v, want ErrNotFound", err)
	}
}

// TestPostgresRepositorySuspension: a suspended user's session no longer authenticates until
// the suspension ends (even a session created after it started); the end is read back.
func TestPostgresRepositorySuspension(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	u, err := repo.CreateUser(ctx, "vlad@example.md", "hash")
	if err != nil {
		t.Fatal(err)
	}
	s := Session{TokenHash: []byte("suspended-hash"), UserID: u.ID, ExpiresAt: now.Add(48 * time.Hour)}
	if err := repo.CreateSession(ctx, s); err != nil {
		t.Fatal(err)
	}
	until := now.Add(24 * time.Hour)
	if err := repo.SuspendUser(ctx, u.ID, until); err != nil {
		t.Fatalf("SuspendUser: %v", err)
	}
	if _, err := repo.UserBySession(ctx, s.TokenHash, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("session while suspended: %v, want ErrNotFound", err)
	}
	got, err := repo.UserBySession(ctx, s.TokenHash, until)
	if err != nil || got.SuspendedUntil == nil || !got.SuspendedUntil.Equal(until) || got.Suspended(until) {
		t.Errorf("when it ends: %+v, %v", got.SuspendedUntil, err)
	}
	if byEmail, _ := repo.UserByEmail(ctx, "vlad@example.md"); !byEmail.Suspended(now) {
		t.Error("UserByEmail doesn't show the suspension")
	}
	// A shorter suspension doesn't cut a longer one; a longer one extends it.
	if err := repo.SuspendUser(ctx, u.ID, until.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.UserByEmail(ctx, "vlad@example.md"); !got.SuspendedUntil.Equal(until) {
		t.Errorf("after a shorter suspension: until %s, want %s", got.SuspendedUntil, until)
	}
	if err := repo.SuspendUser(ctx, u.ID, until.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.UserByEmail(ctx, "vlad@example.md"); !got.SuspendedUntil.Equal(until.Add(time.Hour)) {
		t.Errorf("after a longer suspension: until %s, want %s", got.SuspendedUntil, until.Add(time.Hour))
	}
	if err := repo.SuspendUser(ctx, "not-a-uuid", until); !errors.Is(err, ErrNotFound) {
		t.Errorf("SuspendUser(bad id): %v", err)
	}
	if err := repo.SuspendUser(ctx, "00000000-0000-0000-0000-000000000000", until); !errors.Is(err, ErrNotFound) {
		t.Errorf("SuspendUser(unknown): %v", err)
	}

	// Reactivating ends it at once; twice is fine; unknown IDs are ErrNotFound.
	for range 2 {
		if err := repo.ReactivateUser(ctx, u.ID); err != nil {
			t.Fatalf("ReactivateUser: %v", err)
		}
	}
	if got, _ := repo.UserByEmail(ctx, "vlad@example.md"); got.SuspendedUntil != nil || got.Suspended(now) {
		t.Errorf("after ReactivateUser: until %v, want nil", got.SuspendedUntil)
	}
	if err := repo.ReactivateUser(ctx, "not-a-uuid"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ReactivateUser(bad id): %v", err)
	}
	if err := repo.ReactivateUser(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ReactivateUser(unknown): %v", err)
	}
}

func TestPostgresRepositoryVerification(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	now := time.Now()

	u, err := repo.CreateUser(ctx, "vera@example.md", "hash")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	code := VerificationCode{UserID: u.ID, Channel: ChannelEmail, Target: u.Email, CodeHash: []byte("h1"), ExpiresAt: now.Add(time.Minute)}
	if err := repo.SaveVerificationCode(ctx, code); err != nil {
		t.Fatalf("SaveVerificationCode: %v", err)
	}

	// Two attempts allowed: the third finds no usable code.
	for want := 1; want <= 2; want++ {
		got, err := repo.UseVerificationAttempt(ctx, u.ID, ChannelEmail, 2, now)
		if err != nil || got.Attempts != want || string(got.CodeHash) != "h1" || got.Target != u.Email {
			t.Fatalf("attempt %d = %+v, %v; want attempts %d, hash h1", want, got, err, want)
		}
	}
	if _, err := repo.UseVerificationAttempt(ctx, u.ID, ChannelEmail, 2, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("attempt over the cap: err = %v, want ErrNotFound", err)
	}
	if _, err := repo.UseVerificationAttempt(ctx, u.ID, ChannelPhone, 2, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("other channel: err = %v, want ErrNotFound", err)
	}

	// A new code replaces the old one and resets the attempts; it is unusable once expired.
	code.CodeHash = []byte("h2")
	if err := repo.SaveVerificationCode(ctx, code); err != nil {
		t.Fatalf("SaveVerificationCode (replace): %v", err)
	}
	if _, err := repo.UseVerificationAttempt(ctx, u.ID, ChannelEmail, 2, now.Add(time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired code: err = %v, want ErrNotFound", err)
	}
	if got, err := repo.UseVerificationAttempt(ctx, u.ID, ChannelEmail, 2, now); err != nil || got.Attempts != 1 || string(got.CodeHash) != "h2" {
		t.Errorf("after replace = %+v, %v; want attempts 1, hash h2", got, err)
	}

	if err := repo.ConfirmEmail(ctx, u.ID, now); err != nil {
		t.Fatalf("ConfirmEmail: %v", err)
	}
	if got, _ := repo.UserByEmail(ctx, u.Email); got.EmailVerifiedAt == nil {
		t.Error("email_verified_at not set")
	}
	if err := repo.ConfirmEmail(ctx, u.ID, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("second ConfirmEmail: err = %v, want ErrNotFound (code deleted)", err)
	}
}

func TestPostgresRepositoryPhone(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	now := time.Now()
	const phone = "+37369000001"

	ana, err := repo.CreateUser(ctx, "ana.phone@example.md", "hash")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	ion, err := repo.CreateUser(ctx, "ion.phone@example.md", "hash")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	for _, u := range []User{ana, ion} {
		c := VerificationCode{UserID: u.ID, Channel: ChannelPhone, Target: phone, CodeHash: []byte("h"), ExpiresAt: now.Add(time.Minute)}
		if err := repo.SaveVerificationCode(ctx, c); err != nil {
			t.Fatalf("SaveVerificationCode: %v", err)
		}
	}

	if err := repo.ConfirmPhone(ctx, ana.ID, now); err != nil {
		t.Fatalf("ConfirmPhone(ana): %v", err)
	}
	if got, _ := repo.UserByEmail(ctx, ana.Email); got.Phone != phone || got.PhoneVerifiedAt == nil {
		t.Errorf("ana = %+v; want phone %s verified", got, phone)
	}
	if taken, err := repo.PhoneTakenByOther(ctx, phone, ion.ID); err != nil || !taken {
		t.Errorf("PhoneTakenByOther(ion) = %v, %v; want true", taken, err)
	}
	if taken, err := repo.PhoneTakenByOther(ctx, phone, ana.ID); err != nil || taken {
		t.Errorf("PhoneTakenByOther(ana) = %v, %v; want false (her own number)", taken, err)
	}
	// The unique index rejects a second account; the error aborts the transaction, so this
	// is the last statement of the test.
	if err := repo.ConfirmPhone(ctx, ion.ID, now); !errors.Is(err, ErrPhoneTaken) {
		t.Errorf("ConfirmPhone(ion) err = %v, want ErrPhoneTaken", err)
	}
}

func TestPostgresRepositoryResetPassword(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	now := time.Now()

	u, err := repo.CreateUser(ctx, "rita@example.md", "old-hash")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	other, err := repo.CreateUser(ctx, "other@example.md", "other-hash")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	for i, s := range []Session{
		{TokenHash: []byte("rita-phone"), UserID: u.ID, ExpiresAt: now.Add(time.Hour)},
		{TokenHash: []byte("rita-laptop"), UserID: u.ID, ExpiresAt: now.Add(time.Hour)},
		{TokenHash: []byte("other"), UserID: other.ID, ExpiresAt: now.Add(time.Hour)},
	} {
		if err := repo.CreateSession(ctx, s); err != nil {
			t.Fatalf("CreateSession %d: %v", i, err)
		}
	}

	// No reset code yet: nothing changes, sessions stay.
	if err := repo.ResetPassword(ctx, u.ID, "new-hash", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("without a code: err = %v, want ErrNotFound", err)
	}
	if _, err := repo.UserBySession(ctx, []byte("rita-phone"), now); err != nil {
		t.Fatalf("session deleted although no reset happened: %v", err)
	}

	// An email verification code doesn't count as a reset code.
	code := VerificationCode{UserID: u.ID, Channel: ChannelEmail, Target: u.Email, CodeHash: []byte("h"), ExpiresAt: now.Add(time.Minute)}
	if err := repo.SaveVerificationCode(ctx, code); err != nil {
		t.Fatalf("SaveVerificationCode (email): %v", err)
	}
	if err := repo.ResetPassword(ctx, u.ID, "new-hash", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("with only an email code: err = %v, want ErrNotFound", err)
	}

	code.Channel = ChannelPasswordReset
	if err := repo.SaveVerificationCode(ctx, code); err != nil {
		t.Fatalf("SaveVerificationCode (reset): %v", err)
	}
	if err := repo.ResetPassword(ctx, u.ID, "new-hash", now); err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}

	got, err := repo.UserByEmail(ctx, u.Email)
	if err != nil || got.PasswordHash != "new-hash" || got.EmailVerifiedAt == nil {
		t.Errorf("after reset = %+v, %v; want hash new-hash and email verified", got, err)
	}
	for _, token := range []string{"rita-phone", "rita-laptop"} {
		if _, err := repo.UserBySession(ctx, []byte(token), now); !errors.Is(err, ErrNotFound) {
			t.Errorf("session %s survived the reset (err = %v)", token, err)
		}
	}
	if _, err := repo.UserBySession(ctx, []byte("other"), now); err != nil {
		t.Errorf("another user's session was deleted: %v", err)
	}
	if err := repo.ResetPassword(ctx, u.ID, "newer-hash", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("second ResetPassword: err = %v, want ErrNotFound (code deleted)", err)
	}
}

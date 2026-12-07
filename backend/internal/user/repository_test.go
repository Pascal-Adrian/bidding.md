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

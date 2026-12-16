package user

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
)

// PostgresRepository implements Repository with the sqlc queries in db/queries/{users,sessions}.sql.
type PostgresRepository struct {
	db DB
	q  *dbgen.Queries
}

// DB is what the repository runs on: a pool, a connection or a transaction. Begin is for
// account deletion, which needs its own transaction (on a transaction it opens a savepoint).
type DB interface {
	dbgen.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// NewPostgresRepository works on a pool, a single connection or a transaction.
func NewPostgresRepository(db DB) *PostgresRepository {
	return &PostgresRepository{db: db, q: dbgen.New(db)}
}

// Compile-time check that PostgresRepository satisfies Repository.
var _ Repository = (*PostgresRepository)(nil)

func (r *PostgresRepository) CreateUser(ctx context.Context, email, passwordHash string) (User, error) {
	row, err := r.q.CreateUser(ctx, dbgen.CreateUserParams{Email: email, PasswordHash: passwordHash})
	if errors.Is(err, pgx.ErrNoRows) { // ON CONFLICT DO NOTHING: the email exists
		return User{}, ErrEmailTaken
	}
	if err != nil {
		return User{}, fmt.Errorf("user: create user: %w", err)
	}
	return toUser(row), nil
}

func (r *PostgresRepository) UserByEmail(ctx context.Context, email string) (User, error) {
	row, err := r.q.GetUserByEmail(ctx, email)
	if err != nil {
		return User{}, notFound(err, "get user by email")
	}
	return toUser(row), nil
}

func (r *PostgresRepository) CreateSession(ctx context.Context, s Session) error {
	userID, err := parseUUID(s.UserID)
	if err != nil {
		return err
	}
	err = r.q.CreateSession(ctx, dbgen.CreateSessionParams{
		TokenHash: s.TokenHash,
		UserID:    userID,
		ExpiresAt: pgtype.Timestamptz{Time: s.ExpiresAt, Valid: true},
		UserAgent: s.Device.UserAgent,
		Ip:        s.Device.IP,
	})
	if err != nil {
		return fmt.Errorf("user: create session: %w", err)
	}
	return nil
}

func (r *PostgresRepository) UserBySession(ctx context.Context, tokenHash []byte, now time.Time) (User, error) {
	row, err := r.q.GetUserBySession(ctx, dbgen.GetUserBySessionParams{
		TokenHash: tokenHash,
		Now:       pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		return User{}, notFound(err, "get user by session")
	}
	return toUser(row.User), nil
}

func (r *PostgresRepository) TouchSession(ctx context.Context, tokenHash []byte, now, staleBefore time.Time) error {
	err := r.q.TouchSession(ctx, dbgen.TouchSessionParams{
		TokenHash:   tokenHash,
		Now:         pgtype.Timestamptz{Time: now, Valid: true},
		StaleBefore: pgtype.Timestamptz{Time: staleBefore, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("user: touch session: %w", err)
	}
	return nil
}

func (r *PostgresRepository) SetRole(ctx context.Context, email string, role Role) error {
	n, err := r.q.SetUserRole(ctx, dbgen.SetUserRoleParams{Email: email, Role: dbgen.UserRole(role)})
	if err != nil {
		return fmt.Errorf("user: set role: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) ActiveUserByID(ctx context.Context, userID string) (User, error) {
	var id pgtype.UUID
	if err := id.Scan(userID); err != nil {
		return User{}, ErrNotFound
	}
	row, err := r.q.GetActiveUserByID(ctx, id)
	if err != nil {
		return User{}, notFound(err, "get active user")
	}
	return toUser(row), nil
}

func (r *PostgresRepository) SuspendUser(ctx context.Context, userID string, until time.Time) error {
	var id pgtype.UUID
	if err := id.Scan(userID); err != nil {
		return ErrNotFound
	}
	n, err := r.q.SuspendUser(ctx, dbgen.SuspendUserParams{ID: id, Until: pgtype.Timestamptz{Time: until, Valid: true}})
	if err != nil {
		return fmt.Errorf("user: suspend: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) ReactivateUser(ctx context.Context, userID string) error {
	var id pgtype.UUID
	if err := id.Scan(userID); err != nil {
		return ErrNotFound
	}
	n, err := r.q.ReactivateUser(ctx, id)
	if err != nil {
		return fmt.Errorf("user: reactivate: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) DeleteSession(ctx context.Context, tokenHash []byte) error {
	if err := r.q.DeleteSession(ctx, tokenHash); err != nil {
		return fmt.Errorf("user: delete session: %w", err)
	}
	return nil
}

func (r *PostgresRepository) DeleteUserSessions(ctx context.Context, userID string) error {
	id, err := parseUUID(userID)
	if err != nil {
		return err
	}
	if err := r.q.DeleteUserSessions(ctx, id); err != nil {
		return fmt.Errorf("user: delete user sessions: %w", err)
	}
	return nil
}

func (r *PostgresRepository) DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	n, err := r.q.DeleteExpiredSessions(ctx, pgtype.Timestamptz{Time: now, Valid: true})
	if err != nil {
		return 0, fmt.Errorf("user: delete expired sessions: %w", err)
	}
	return n, nil
}

func (r *PostgresRepository) SaveVerificationCode(ctx context.Context, c VerificationCode) error {
	userID, err := parseUUID(c.UserID)
	if err != nil {
		return err
	}
	err = r.q.UpsertVerificationCode(ctx, dbgen.UpsertVerificationCodeParams{
		UserID:    userID,
		Channel:   dbgen.VerificationChannel(c.Channel),
		Target:    c.Target,
		CodeHash:  c.CodeHash,
		ExpiresAt: pgtype.Timestamptz{Time: c.ExpiresAt, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("user: save verification code: %w", err)
	}
	return nil
}

func (r *PostgresRepository) UseVerificationAttempt(ctx context.Context, userID string, ch Channel, maxAttempts int, now time.Time) (VerificationCode, error) {
	id, err := parseUUID(userID)
	if err != nil {
		return VerificationCode{}, err
	}
	row, err := r.q.UseVerificationAttempt(ctx, dbgen.UseVerificationAttemptParams{
		UserID:      id,
		Channel:     dbgen.VerificationChannel(ch),
		Now:         pgtype.Timestamptz{Time: now, Valid: true},
		MaxAttempts: int32(maxAttempts),
	})
	if err != nil {
		return VerificationCode{}, notFound(err, "use verification attempt")
	}
	return VerificationCode{
		UserID:    row.UserID.String(),
		Channel:   Channel(row.Channel),
		Target:    row.Target,
		CodeHash:  row.CodeHash,
		Attempts:  int(row.Attempts),
		ExpiresAt: row.ExpiresAt.Time,
	}, nil
}

func (r *PostgresRepository) ConfirmEmail(ctx context.Context, userID string, now time.Time) error {
	id, err := parseUUID(userID)
	if err != nil {
		return err
	}
	n, err := r.q.ConfirmEmail(ctx, dbgen.ConfirmEmailParams{UserID: id, Now: pgtype.Timestamptz{Time: now, Valid: true}})
	if err != nil {
		return fmt.Errorf("user: confirm email: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) PhoneTakenByOther(ctx context.Context, phone, userID string) (bool, error) {
	id, err := parseUUID(userID)
	if err != nil {
		return false, err
	}
	taken, err := r.q.PhoneTakenByOther(ctx, dbgen.PhoneTakenByOtherParams{Phone: pgtype.Text{String: phone, Valid: true}, UserID: id})
	if err != nil {
		return false, fmt.Errorf("user: phone taken by other: %w", err)
	}
	return taken, nil
}

func (r *PostgresRepository) ConfirmPhone(ctx context.Context, userID string, now time.Time) error {
	id, err := parseUUID(userID)
	if err != nil {
		return err
	}
	n, err := r.q.ConfirmPhone(ctx, dbgen.ConfirmPhoneParams{UserID: id, Now: pgtype.Timestamptz{Time: now, Valid: true}})
	// pgx reports Postgres errors as *pgconn.PgError; 23505 is unique_violation.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_phone_key" {
		return ErrPhoneTaken
	}
	if err != nil {
		return fmt.Errorf("user: confirm phone: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// notFound turns pgx's "no rows" into ErrNotFound and wraps anything else.
func notFound(err error, op string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("user: %s: %w", op, err)
}

// parseUUID converts a UUID string into pgx's type. A malformed ID can't exist in the table,
// so it is reported as ErrNotFound rather than a database error.
func parseUUID(s string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(s); err != nil {
		return pgtype.UUID{}, ErrNotFound
	}
	return id, nil
}

// toUser converts a sqlc row into the domain type.
func toUser(row dbgen.User) User {
	return User{
		ID:              row.ID.String(),
		Email:           row.Email,
		PasswordHash:    row.PasswordHash,
		Role:            Role(row.Role),
		Phone:           row.Phone.String, // "" when NULL
		EmailVerifiedAt: timePtr(row.EmailVerifiedAt),
		PhoneVerifiedAt: timePtr(row.PhoneVerifiedAt),
		SuspendedUntil:  timePtr(row.SuspendedUntil),
		CreatedAt:       row.CreatedAt.Time,
		DisplayName:     row.DisplayName,
		City:            row.City,
		AvatarKey:       row.AvatarKey,
		Notify: NotificationPrefs{
			Outbid: row.NotifyOutbid, Watched: row.NotifyWatched, Results: row.NotifyResults, News: row.NotifyNews,
		},
	}
}

func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

func (r *PostgresRepository) ResetPassword(ctx context.Context, userID, passwordHash string, now time.Time) error {
	id, err := parseUUID(userID)
	if err != nil {
		return err
	}
	n, err := r.q.ResetPassword(ctx, dbgen.ResetPasswordParams{
		UserID:       id,
		PasswordHash: passwordHash,
		Now:          pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("user: reset password: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

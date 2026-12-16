package notification

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// PostgresRepository implements Repository with the sqlc queries in db/queries/notifications.sql.
type PostgresRepository struct {
	q *dbgen.Queries
}

// NewPostgresRepository works on a pool, a single connection or a transaction (all dbgen.DBTX).
func NewPostgresRepository(db dbgen.DBTX) *PostgresRepository {
	return &PostgresRepository{q: dbgen.New(db)}
}

func (r *PostgresRepository) Prefs(ctx context.Context, userID string) (Prefs, error) {
	var id pgtype.UUID
	if err := id.Scan(userID); err != nil {
		return Prefs{}, ErrNotFound
	}
	row, err := r.q.GetNotificationPrefs(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Prefs{}, ErrNotFound
	}
	if err != nil {
		return Prefs{}, fmt.Errorf("notification: prefs: %w", err)
	}
	return Prefs{Outbid: row.NotifyOutbid, Results: row.NotifyResults, Deleted: row.Deleted}, nil
}

// Compile-time check that PostgresRepository satisfies Repository.
var _ Repository = (*PostgresRepository)(nil)

func (r *PostgresRepository) Create(ctx context.Context, n Notification) (Notification, error) {
	ids, err := parseUUIDs(n.ID, n.UserID, n.AuctionID, n.ListingID)
	if err != nil {
		return Notification{}, err
	}
	hasAmount := n.Amount != (money.Money{}) // NULL for the kinds without an amount
	row, err := r.q.CreateNotification(ctx, dbgen.CreateNotificationParams{
		ID:          ids[0],
		UserID:      ids[1],
		Kind:        dbgen.NotificationKind(n.Kind),
		Role:        dbgen.NotificationRole(n.Role),
		AuctionID:   ids[2],
		ListingID:   ids[3],
		AmountMinor: pgtype.Int8{Int64: n.Amount.Amount, Valid: hasAmount},
		Currency:    dbgen.NullCurrencyCode{CurrencyCode: dbgen.CurrencyCode(n.Amount.Currency), Valid: hasAmount},
		CreatedAt:   timestamptz(n.CreatedAt),
	})
	if errors.Is(err, pgx.ErrNoRows) { // INSERT … SELECT found no listing
		return Notification{}, ErrNotFound
	}
	// pgx reports Postgres errors as *pgconn.PgError; 23505 is unique_violation.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "notifications_pkey" {
		return Notification{}, ErrAlreadyStored
	}
	if err != nil {
		return Notification{}, fmt.Errorf("notification: create: %w", err)
	}
	return toNotification(row), nil
}

func (r *PostgresRepository) List(ctx context.Context, userID, before string, limit int) ([]Notification, error) {
	uid, err := parseUUID(userID)
	if err != nil {
		return nil, nil // no such user, so no notifications
	}
	var beforeID pgtype.UUID // NULL: from the newest
	if before != "" {
		if beforeID, err = parseUUID(before); err != nil {
			return nil, fmt.Errorf("notification: list: bad cursor %q", before)
		}
	}
	rows, err := r.q.ListNotifications(ctx, dbgen.ListNotificationsParams{
		UserID: uid, Before: beforeID, PageSize: int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("notification: list: %w", err)
	}
	ns := make([]Notification, len(rows))
	for i, row := range rows {
		ns[i] = toNotification(row)
	}
	return ns, nil
}

func (r *PostgresRepository) CountUnread(ctx context.Context, userID string) (int, error) {
	uid, err := parseUUID(userID)
	if err != nil {
		return 0, nil
	}
	n, err := r.q.CountUnreadNotifications(ctx, uid)
	if err != nil {
		return 0, fmt.Errorf("notification: count unread: %w", err)
	}
	return int(n), nil
}

func (r *PostgresRepository) MarkRead(ctx context.Context, userID, id string, now time.Time) error {
	ids, err := parseUUIDs(userID, id)
	if err != nil {
		return err
	}
	n, err := r.q.MarkNotificationRead(ctx, dbgen.MarkNotificationReadParams{
		Now: timestamptz(now), ID: ids[1], UserID: ids[0],
	})
	if err != nil {
		return fmt.Errorf("notification: mark read: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) MarkAllRead(ctx context.Context, userID string, now time.Time) (int, error) {
	uid, err := parseUUID(userID)
	if err != nil {
		return 0, nil
	}
	n, err := r.q.MarkAllNotificationsRead(ctx, dbgen.MarkAllNotificationsReadParams{Now: timestamptz(now), UserID: uid})
	if err != nil {
		return 0, fmt.Errorf("notification: mark all read: %w", err)
	}
	return int(n), nil
}

func toNotification(row dbgen.Notification) Notification {
	n := Notification{
		ID:           row.ID.String(),
		UserID:       row.UserID.String(),
		Kind:         Kind(row.Kind),
		Role:         Role(row.Role),
		AuctionID:    row.AuctionID.String(),
		ListingID:    row.ListingID.String(),
		ListingTitle: row.ListingTitle,
		CreatedAt:    row.CreatedAt.Time.UTC(),
	}
	if row.AmountMinor.Valid {
		n.Amount = money.Money{Amount: row.AmountMinor.Int64, Currency: money.Currency(row.Currency.CurrencyCode)}
	}
	if row.ReadAt.Valid {
		n.ReadAt = row.ReadAt.Time.UTC()
	}
	return n
}

func timestamptz(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

// parseUUID converts an ID into pgx's type. A malformed ID can't be in the table, so it is
// reported as ErrNotFound rather than a database error.
func parseUUID(s string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(s); err != nil {
		return pgtype.UUID{}, ErrNotFound
	}
	return id, nil
}

func parseUUIDs(ss ...string) ([]pgtype.UUID, error) {
	ids := make([]pgtype.UUID, len(ss))
	for i, s := range ss {
		id, err := parseUUID(s)
		if err != nil {
			return nil, err
		}
		ids[i] = id
	}
	return ids, nil
}

package user

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
)

// AccountRepository on Postgres: the queries in db/queries/account.sql.
var _ AccountRepository = (*PostgresRepository)(nil)

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func (r *PostgresRepository) UserByID(ctx context.Context, id string) (User, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return User{}, err
	}
	row, err := r.q.GetUserByID(ctx, uid)
	if err != nil {
		return User{}, notFound(err, "get user by id")
	}
	return toUser(row), nil
}

func (r *PostgresRepository) UpdateProfile(ctx context.Context, id, displayName, city string) (User, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return User{}, err
	}
	row, err := r.q.UpdateProfile(ctx, dbgen.UpdateProfileParams{ID: uid, DisplayName: displayName, City: city})
	if err != nil {
		return User{}, notFound(err, "update profile")
	}
	return toUser(row), nil
}

func (r *PostgresRepository) SetAvatarKey(ctx context.Context, id, key string) (string, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return "", err
	}
	previous, err := r.q.SetAvatarKey(ctx, dbgen.SetAvatarKeyParams{ID: uid, AvatarKey: key})
	if err != nil {
		return "", notFound(err, "set avatar")
	}
	return previous, nil
}

func (r *PostgresRepository) UpdateNotificationPrefs(ctx context.Context, id string, p NotificationPrefs) (User, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return User{}, err
	}
	row, err := r.q.UpdateNotificationPrefs(ctx, dbgen.UpdateNotificationPrefsParams{
		ID: uid, Outbid: p.Outbid, Watched: p.Watched, Results: p.Results, News: p.News,
	})
	if err != nil {
		return User{}, notFound(err, "update notification preferences")
	}
	return toUser(row), nil
}

func (r *PostgresRepository) ChangePassword(ctx context.Context, id, passwordHash string, keepTokenHash []byte) error {
	uid, err := parseUUID(id)
	if err != nil {
		return err
	}
	n, err := r.q.ChangePassword(ctx, dbgen.ChangePasswordParams{UserID: uid, PasswordHash: passwordHash, KeepTokenHash: keepTokenHash})
	if err != nil {
		return fmt.Errorf("user: change password: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) Sessions(ctx context.Context, userID string, currentTokenHash []byte, now time.Time) ([]DeviceSession, error) {
	uid, err := parseUUID(userID)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSessions(ctx, dbgen.ListSessionsParams{UserID: uid, CurrentTokenHash: currentTokenHash, Now: ts(now)})
	if err != nil {
		return nil, fmt.Errorf("user: list sessions: %w", err)
	}
	out := make([]DeviceSession, len(rows))
	for i, row := range rows {
		out[i] = DeviceSession{
			ID: row.ID.String(), Browser: row.UserAgent, IP: row.Ip, Current: row.Current,
			CreatedAt: row.CreatedAt.Time, LastSeenAt: row.LastSeenAt.Time,
		}
	}
	return out, nil
}

func (r *PostgresRepository) DeleteSessionByID(ctx context.Context, userID, sessionID string) error {
	uid, err := parseUUID(userID)
	if err != nil {
		return err
	}
	sid, err := parseUUID(sessionID)
	if err != nil {
		return err
	}
	n, err := r.q.DeleteSessionByID(ctx, dbgen.DeleteSessionByIDParams{UserID: uid, ID: sid})
	if err != nil {
		return fmt.Errorf("user: delete session: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) DeleteOtherSessions(ctx context.Context, userID string, keepTokenHash []byte) (int64, error) {
	uid, err := parseUUID(userID)
	if err != nil {
		return 0, err
	}
	n, err := r.q.DeleteOtherSessions(ctx, dbgen.DeleteOtherSessionsParams{UserID: uid, KeepTokenHash: keepTokenHash})
	if err != nil {
		return 0, fmt.Errorf("user: delete other sessions: %w", err)
	}
	return n, nil
}

// DeleteAccount runs in one transaction: it locks the users row (LockAccount), counts what is
// still running (AccountObligations) and only then anonymizes. Bids and listing submits lock the
// same row (FOR SHARE), so none can slip in between the count and the deletion.
func (r *PostgresRepository) DeleteAccount(ctx context.Context, id string, now time.Time) (string, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return "", err
	}
	var avatar string
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if _, err := q.LockAccount(ctx, uid); err != nil {
			return notFound(err, "lock account")
		}
		row, err := q.AccountObligations(ctx, uid)
		if err != nil {
			return fmt.Errorf("user: account obligations: %w", err)
		}
		if o := (ObligationsError{Listings: int(row.Listings), LeadingBids: int(row.LeadingBids), Deals: int(row.Deals)}); o.Any() {
			return &o
		}
		if avatar, err = q.DeleteAccount(ctx, dbgen.DeleteAccountParams{ID: uid, Now: ts(now)}); err != nil {
			return notFound(err, "delete account")
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return avatar, nil
}

func (r *PostgresRepository) Watch(ctx context.Context, userID, listingID string) error {
	uid, err := parseUUID(userID)
	if err != nil {
		return err
	}
	lid, err := parseUUID(listingID)
	if err != nil {
		return ErrNotWatchable
	}
	ok, err := r.q.ListingWatchable(ctx, lid)
	if err != nil {
		return fmt.Errorf("user: listing watchable: %w", err)
	}
	if !ok {
		return ErrNotWatchable
	}
	if err := r.q.WatchListing(ctx, dbgen.WatchListingParams{UserID: uid, ListingID: lid}); err != nil {
		return fmt.Errorf("user: watch: %w", err)
	}
	return nil
}

func (r *PostgresRepository) Unwatch(ctx context.Context, userID, listingID string) error {
	uid, err := parseUUID(userID)
	if err != nil {
		return err
	}
	lid, err := parseUUID(listingID)
	if err != nil {
		return nil // nothing to unwatch
	}
	if err := r.q.UnwatchListing(ctx, dbgen.UnwatchListingParams{UserID: uid, ListingID: lid}); err != nil {
		return fmt.Errorf("user: unwatch: %w", err)
	}
	return nil
}

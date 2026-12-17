package messaging

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
)

// PostgresRepository implements Repository with the sqlc queries in db/queries/messaging.sql.
type PostgresRepository struct {
	q *dbgen.Queries
}

// NewPostgresRepository works on a pool, a single connection or a transaction (all dbgen.DBTX).
func NewPostgresRepository(db dbgen.DBTX) *PostgresRepository {
	return &PostgresRepository{q: dbgen.New(db)}
}

// Compile-time check that PostgresRepository satisfies Repository.
var _ Repository = (*PostgresRepository)(nil)

func (r *PostgresRepository) OpenThread(ctx context.Context, t Thread) (Thread, error) {
	ids, err := parseUUIDs(t.AuctionID, t.ListingID, t.SellerID, t.BuyerID)
	if err != nil {
		return Thread{}, err
	}
	row, err := r.q.OpenThread(ctx, dbgen.OpenThreadParams{AuctionID: ids[0], ListingID: ids[1],
		SellerID: ids[2], BuyerID: ids[3], OpenedAt: timestamptz(t.OpenedAt)})
	if err != nil {
		return Thread{}, fmt.Errorf("messaging: open thread: %w", err)
	}
	return toThread(row, 0), nil
}

func (r *PostgresRepository) Thread(ctx context.Context, id string) (Thread, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return Thread{}, err
	}
	row, err := r.q.GetThread(ctx, uid)
	if err != nil {
		return Thread{}, notFound(err, "get thread")
	}
	return toThread(row, 0), nil
}

func (r *PostgresRepository) ThreadsFor(ctx context.Context, userID string) ([]Thread, error) {
	uid, err := parseUUID(userID)
	if err != nil {
		return nil, nil // an ID that can't exist has no threads
	}
	rows, err := r.q.ListThreadsForUser(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("messaging: list threads: %w", err)
	}
	threads := make([]Thread, len(rows))
	for i, row := range rows {
		threads[i] = toThread(row, 0)
	}
	return threads, nil
}

func (r *PostgresRepository) AllThreads(ctx context.Context, f AdminFilter) ([]Thread, error) {
	rows, err := r.q.ListThreadsForAdmin(ctx, dbgen.ListThreadsForAdminParams{OverdueOnly: f.OverdueOnly, ReportedOnly: f.ReportedOnly})
	if err != nil {
		return nil, fmt.Errorf("messaging: list all threads: %w", err)
	}
	threads := make([]Thread, len(rows))
	for i, row := range rows {
		threads[i] = toThread(row.DealThread, int(row.ReportCount))
	}
	return threads, nil
}

func (r *PostgresRepository) ThreadsOfAuctions(ctx context.Context, auctionIDs []string) ([]Thread, error) {
	ids, err := parseUUIDs(auctionIDs...)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListThreadsOfAuctions(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("messaging: threads of auctions: %w", err)
	}
	threads := make([]Thread, len(rows))
	for i, row := range rows {
		threads[i] = toThread(row, 0)
	}
	return threads, nil
}

func (r *PostgresRepository) CloseThreads(ctx context.Context, auctionID, buyerID string, now time.Time) error {
	aid, err := parseUUID(auctionID)
	if err != nil {
		return nil // no such auction, nothing to close
	}
	var bid pgtype.UUID // NULL: every thread of the auction
	if buyerID != "" {
		if bid, err = parseUUID(buyerID); err != nil {
			return nil
		}
	}
	if err := r.q.CloseThreads(ctx, dbgen.CloseThreadsParams{AuctionID: aid, BuyerID: bid, Now: timestamptz(now)}); err != nil {
		return fmt.Errorf("messaging: close threads: %w", err)
	}
	return nil
}

func (r *PostgresRepository) FlagOverdue(ctx context.Context, auctionID, buyerID string, now time.Time) error {
	ids, err := parseUUIDs(auctionID, buyerID)
	if err != nil {
		return nil
	}
	if err := r.q.FlagThreadOverdue(ctx, dbgen.FlagThreadOverdueParams{AuctionID: ids[0], BuyerID: ids[1], Now: timestamptz(now)}); err != nil {
		return fmt.Errorf("messaging: flag overdue: %w", err)
	}
	return nil
}

func (r *PostgresRepository) AddMessage(ctx context.Context, m Message) (Message, error) {
	ids, err := parseUUIDs(m.ThreadID, m.AuthorID)
	if err != nil {
		return Message{}, err
	}
	row, err := r.q.InsertMessage(ctx, dbgen.InsertMessageParams{ThreadID: ids[0], AuthorID: ids[1],
		AuthorRole: dbgen.MessageAuthorRole(m.AuthorRole), Body: m.Body, CreatedAt: timestamptz(m.CreatedAt)})
	if err != nil {
		return Message{}, fmt.Errorf("messaging: add message: %w", err)
	}
	return toMessage(row, 0), nil
}

func (r *PostgresRepository) Messages(ctx context.Context, threadID string) ([]Message, error) {
	uid, err := parseUUID(threadID)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListMessages(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("messaging: list messages: %w", err)
	}
	msgs := make([]Message, len(rows))
	for i, row := range rows {
		msgs[i] = toMessage(row.Message, int(row.ReportCount))
	}
	slices.Reverse(msgs) // the query returns the newest first, so its cap drops the oldest
	return msgs, nil
}

func (r *PostgresRepository) Message(ctx context.Context, id string) (Message, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return Message{}, err
	}
	row, err := r.q.GetMessage(ctx, uid)
	if err != nil {
		return Message{}, notFound(err, "get message")
	}
	return toMessage(row, 0), nil
}

func (r *PostgresRepository) Report(ctx context.Context, messageID, reporterID, reason string, at time.Time) (bool, error) {
	ids, err := parseUUIDs(messageID, reporterID)
	if err != nil {
		return false, err
	}
	n, err := r.q.InsertReport(ctx, dbgen.InsertReportParams{MessageID: ids[0], ReporterID: ids[1], Reason: reason, ReportedAt: timestamptz(at)})
	if err != nil {
		return false, fmt.Errorf("messaging: report: %w", err)
	}
	return n == 1, nil
}

func (r *PostgresRepository) AddAction(ctx context.Context, a ModeratorAction) (ModeratorAction, error) {
	ids, err := parseUUIDs(a.ThreadID, a.ModeratorID)
	if err != nil {
		return ModeratorAction{}, err
	}
	var target pgtype.UUID
	if a.TargetUserID != "" {
		if target, err = parseUUID(a.TargetUserID); err != nil {
			return ModeratorAction{}, err
		}
	}
	var until pgtype.Timestamptz
	if !a.Until.IsZero() {
		until = timestamptz(a.Until)
	}
	row, err := r.q.InsertModeratorAction(ctx, dbgen.InsertModeratorActionParams{ThreadID: ids[0], ModeratorID: ids[1],
		Action: dbgen.ModeratorActionKind(a.Action), TargetUserID: target, Note: a.Note, UntilAt: until, TakenAt: timestamptz(a.TakenAt)})
	if err != nil {
		return ModeratorAction{}, fmt.Errorf("messaging: add action: %w", err)
	}
	return toAction(row), nil
}

func (r *PostgresRepository) Actions(ctx context.Context, threadID string) ([]ModeratorAction, error) {
	uid, err := parseUUID(threadID)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListModeratorActions(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("messaging: list actions: %w", err)
	}
	actions := make([]ModeratorAction, len(rows))
	for i, row := range rows {
		actions[i] = toAction(row)
	}
	return actions, nil
}

func toThread(row dbgen.DealThread, reports int) Thread {
	return Thread{
		ID: row.ID.String(), AuctionID: row.AuctionID.String(), ListingID: row.ListingID.String(),
		SellerID: row.SellerID.String(), BuyerID: row.BuyerID.String(), OpenedAt: timeOf(row.OpenedAt),
		ClosedAt: timeOf(row.ClosedAt), OverdueAt: timeOf(row.OverdueAt), Reports: reports,
	}
}

func toMessage(row dbgen.Message, reports int) Message {
	return Message{
		ID: row.ID.String(), ThreadID: row.ThreadID.String(), AuthorID: row.AuthorID.String(),
		AuthorRole: Role(row.AuthorRole), Body: row.Body, CreatedAt: timeOf(row.CreatedAt), Reports: reports,
	}
}

func toAction(row dbgen.ModeratorAction) ModeratorAction {
	a := ModeratorAction{
		ID: row.ID.String(), ThreadID: row.ThreadID.String(), ModeratorID: row.ModeratorID.String(),
		Action: Action(row.Action), Note: row.Note, Until: timeOf(row.UntilAt), TakenAt: timeOf(row.TakenAt),
	}
	if row.TargetUserID.Valid {
		a.TargetUserID = row.TargetUserID.String()
	}
	return a
}

func notFound(err error, op string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("messaging: %s: %w", op, err)
}

func timestamptz(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

// timeOf returns the zero time for NULL.
func timeOf(t pgtype.Timestamptz) time.Time {
	if !t.Valid {
		return time.Time{}
	}
	return t.Time.UTC()
}

// parseUUID converts an ID into pgx's type. A malformed ID can't be in the tables: ErrNotFound.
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

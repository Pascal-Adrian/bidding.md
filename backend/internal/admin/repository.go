package admin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
)

// PostgresRepository implements Repository with the sqlc queries in db/queries/admin.sql.
type PostgresRepository struct {
	q *dbgen.Queries
}

func NewPostgresRepository(db dbgen.DBTX) *PostgresRepository {
	return &PostgresRepository{q: dbgen.New(db)}
}

// Compile-time check that PostgresRepository satisfies Repository.
var _ Repository = (*PostgresRepository)(nil)

func (r *PostgresRepository) ReviewQueue(ctx context.Context) ([]QueueItem, error) {
	rows, err := r.q.AdminReviewQueue(ctx)
	if err != nil {
		return nil, fmt.Errorf("admin: review queue: %w", err)
	}
	items := make([]QueueItem, len(rows))
	ids := make([]pgtype.UUID, len(rows))
	index := make(map[string]int, len(rows)) // listing ID → position in items
	for i, row := range rows {
		ids[i] = row.ID
		index[row.ID.String()] = i
		items[i] = QueueItem{
			ListingID: row.ID.String(), Title: row.Title, Description: row.Description,
			Currency: string(row.Currency), StartPrice: row.StartPriceMinor.Int64,
			Reserve: row.ReserveMinor.Int64, BuyNow: row.BuyNowMinor.Int64,
			StartPriceEUR: row.PriceEurMinor, SubmittedAt: timeOf(row.SubmittedAt),
			ReviewedAt: timeOf(row.ReviewedAt), StartsAt: timeOf(row.AuctionStartsAt),
			EndsAt: timeOf(row.AuctionEndsAt),
			Car: Car{
				Make: row.Make, Model: row.Model, Year: int(row.Year), MileageKm: int(row.MileageKm),
				Fuel: string(row.Fuel), Gearbox: string(row.Gearbox), Drivetrain: string(row.Drivetrain),
				Body: row.Body, EngineCC: int(row.EngineCc), PowerHP: int(row.PowerHp),
				Color: string(row.Color), VIN: row.Vin, Region: row.Region, Sector: row.Sector,
				Highlights: row.Highlights,
			},
			Seller: Seller{ID: row.SellerID.String(), Email: row.SellerEmail, Name: row.SellerName,
				Since: timeOf(row.SellerSince), Sales: int(row.SellerSales)},
			Photos: []string{},
		}
	}
	if len(rows) == 0 {
		return items, nil
	}
	photos, err := r.q.AdminQueuePhotos(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("admin: queue photos: %w", err)
	}
	for _, p := range photos {
		if i, ok := index[p.ListingID.String()]; ok {
			items[i].Photos = append(items[i].Photos, p.StorageKey)
		}
	}
	return items, nil
}

func (r *PostgresRepository) Deals(ctx context.Context) ([]Deal, error) {
	rows, err := r.q.AdminDeals(ctx)
	if err != nil {
		return nil, fmt.Errorf("admin: deals: %w", err)
	}
	deals := make([]Deal, len(rows))
	for i, row := range rows {
		deals[i] = Deal{
			ThreadID: row.ThreadID.String(), AuctionID: row.AuctionID.String(),
			ListingID: row.ListingID.String(), Title: row.Title, Currency: string(row.Currency),
			AuctionState: string(row.State), EndedAt: timeOf(row.EndsAt), Price: row.PriceMinor.Int64,
			HasReserve: row.HasReserve, ReserveMet: row.ReserveMet.Bool, CurrentBuyer: row.CurrentBuyer,
			Buyer: Party{ID: row.BuyerID.String(), Email: row.BuyerEmail, Name: row.BuyerName,
				Steps: StepsDone(row.BuyerSteps, row.BuyerConfirmedAt.Valid)},
			Seller: Party{ID: row.SellerID.String(), Email: row.SellerEmail, Name: row.SellerName,
				Steps: StepsDone(row.SellerSteps, row.SellerConfirmedAt.Valid)},
			OrderStatus: row.OrderStatus, DeadlineAt: timeOf(row.DeadlineAt),
			OpenedAt: timeOf(row.OpenedAt), ClosedAt: timeOf(row.ClosedAt), OverdueAt: timeOf(row.OverdueAt),
			Reports: int(row.Reports),
		}
	}
	return deals, nil
}

func (r *PostgresRepository) DealReports(ctx context.Context, threadID string) ([]Report, error) {
	id, err := parseUUID(threadID)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.AdminDealReports(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("admin: deal reports: %w", err)
	}
	reports := make([]Report, len(rows))
	for i, row := range rows {
		reports[i] = Report{MessageID: row.MessageID.String(), ReporterID: row.ReporterID.String(),
			ReporterRole: row.ReporterRole, Reason: row.Reason, ReportedAt: timeOf(row.ReportedAt)}
	}
	return reports, nil
}

func (r *PostgresRepository) Users(ctx context.Context, f UserFilter) ([]User, int, error) {
	rows, err := r.q.AdminUsers(ctx, dbgen.AdminUsersParams{
		Query:      pgtype.Text{String: escapeLike(f.Query), Valid: f.Query != ""},
		PageOffset: int32((f.Page - 1) * f.PageSize), // bounded by the service's limits
		PageSize:   int32(f.PageSize),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("admin: users: %w", err)
	}
	users := make([]User, len(rows))
	total := 0
	for i, row := range rows {
		total = int(row.Total)
		users[i] = User{
			ID: row.ID.String(), Email: row.Email, Name: row.DisplayName, Role: string(row.Role),
			CreatedAt: timeOf(row.CreatedAt), EmailVerified: row.EmailVerifiedAt.Valid,
			PhoneVerified: row.PhoneVerifiedAt.Valid, SuspendedUntil: timeOf(row.SuspendedUntil),
			Purchases: int(row.Purchases), Sales: int(row.Sales), BackedOut: int(row.BackedOut),
		}
	}
	return users, total, nil
}

func (r *PostgresRepository) UserRole(ctx context.Context, userID string) (string, error) {
	id, err := parseUUID(userID)
	if err != nil {
		return "", err
	}
	row, err := r.q.AdminUser(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("admin: user: %w", err)
	}
	if row.DeletedAt.Valid {
		return "", ErrNotFound
	}
	return string(row.Role), nil
}

func (r *PostgresRepository) LogEvent(ctx context.Context, name string, payload []byte, at time.Time) error {
	err := r.q.InsertEventLog(ctx, dbgen.InsertEventLogParams{Name: name, Payload: payload,
		LoggedAt: pgtype.Timestamptz{Time: at, Valid: true}})
	if err != nil {
		return fmt.Errorf("admin: log event: %w", err)
	}
	return nil
}

func (r *PostgresRepository) Events(ctx context.Context, before int64, limit int) ([]LoggedEvent, error) {
	rows, err := r.q.ListEventLog(ctx, dbgen.ListEventLogParams{Before: before, PageSize: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("admin: events: %w", err)
	}
	events := make([]LoggedEvent, len(rows))
	for i, row := range rows {
		events[i] = LoggedEvent{ID: row.ID, Name: row.Name, Payload: row.Payload, LoggedAt: timeOf(row.LoggedAt)}
	}
	return events, nil
}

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

// escapeLike escapes LIKE's wildcards so the users' search matches the text literally.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

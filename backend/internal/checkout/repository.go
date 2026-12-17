package checkout

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// PostgresRepository implements Repository with the sqlc queries in db/queries/orders.sql.
type PostgresRepository struct {
	q *dbgen.Queries
}

// NewPostgresRepository works on a pool, a single connection or a transaction (all dbgen.DBTX).
func NewPostgresRepository(db dbgen.DBTX) *PostgresRepository {
	return &PostgresRepository{q: dbgen.New(db)}
}

var _ Repository = (*PostgresRepository)(nil)

func (r *PostgresRepository) CreateOrder(ctx context.Context, o Order) (Order, error) {
	ids, err := parseUUIDs(o.AuctionID, o.ListingID, o.BuyerID, o.SellerID)
	if err != nil {
		return Order{}, fmt.Errorf("checkout: create order: %w", err)
	}
	row, err := r.q.CreateOrder(ctx, dbgen.CreateOrderParams{
		AuctionID: ids[0], ListingID: ids[1], BuyerID: ids[2], SellerID: ids[3],
		PriceMinor: o.Price.Amount, Currency: dbgen.CurrencyCode(o.Price.Currency),
		DeadlineAt: timestamptz(o.DeadlineAt), CreatedAt: timestamptz(o.CreatedAt),
	})
	if errors.Is(err, pgx.ErrNoRows) { // ON CONFLICT DO NOTHING: the auction has an open order
		open, err := r.q.GetOpenOrderByAuction(ctx, ids[0])
		if err != nil {
			return Order{}, notFound(err, "open order by auction")
		}
		return toOrder(open), nil
	}
	if err != nil {
		return Order{}, fmt.Errorf("checkout: create order: %w", err)
	}
	return toOrder(row), nil
}

func (r *PostgresRepository) Details(ctx context.Context, id string) (Details, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return Details{}, err
	}
	row, err := r.q.GetOrderDetails(ctx, uid)
	if err != nil {
		return Details{}, notFound(err, "details")
	}
	return toDetails(dbgen.GetOrderDetailsByAuctionRow(row)), nil
}

func (r *PostgresRepository) DetailsByAuction(ctx context.Context, auctionID, userID string) (Details, error) {
	ids, err := parseUUIDs(auctionID, userID)
	if err != nil {
		return Details{}, err
	}
	row, err := r.q.GetOrderDetailsByAuction(ctx, dbgen.GetOrderDetailsByAuctionParams{AuctionID: ids[0], UserID: ids[1]})
	if err != nil {
		return Details{}, notFound(err, "details by auction")
	}
	return toDetails(row), nil
}

func (r *PostgresRepository) Cancel(ctx context.Context, auctionID, buyerID string, now time.Time) (Order, error) {
	ids, err := parseUUIDs(auctionID, buyerID)
	if err != nil {
		return Order{}, ErrConflict // no such order to cancel
	}
	row, err := r.q.CancelOrder(ctx, dbgen.CancelOrderParams{AuctionID: ids[0], BuyerID: ids[1], Now: timestamptz(now)})
	if err != nil {
		return Order{}, conflict(err, "cancel")
	}
	return toOrder(row), nil
}

func (r *PostgresRepository) CancelOpen(ctx context.Context, auctionID string, now time.Time) error {
	id, err := parseUUID(auctionID)
	if err != nil {
		return nil // no such auction, so no open order
	}
	if _, err := r.q.CancelOpenOrder(ctx, dbgen.CancelOpenOrderParams{AuctionID: id, Now: timestamptz(now)}); err != nil {
		return fmt.Errorf("checkout: cancel open order: %w", err)
	}
	return nil
}

func (r *PostgresRepository) OrderBuyers(ctx context.Context, auctionIDs []string) (map[string]string, error) {
	ids, err := parseUUIDs(auctionIDs...)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListOrderBuyers(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("checkout: order buyers: %w", err)
	}
	buyers := make(map[string]string, len(rows))
	for _, row := range rows {
		buyers[row.AuctionID.String()] = row.BuyerID.String()
	}
	return buyers, nil
}

func (r *PostgresRepository) OpenOrders(ctx context.Context) ([]Order, error) {
	rows, err := r.q.ListOpenOrders(ctx)
	if err != nil {
		return nil, fmt.Errorf("checkout: open orders: %w", err)
	}
	orders := make([]Order, len(rows))
	for i, row := range rows {
		orders[i] = toOrder(row)
	}
	return orders, nil
}

func (r *PostgresRepository) CompletedPurchases(ctx context.Context, buyerID string) (int, error) {
	id, err := parseUUID(buyerID)
	if err != nil {
		return 0, nil // no such user, so no purchases
	}
	n, err := r.q.CountCompletedPurchases(ctx, id)
	if err != nil {
		return 0, fmt.Errorf("checkout: count completed purchases: %w", err)
	}
	return int(n), nil
}

func (r *PostgresRepository) MarkOverdue(ctx context.Context, now time.Time) ([]Order, error) {
	rows, err := r.q.MarkOrdersOverdue(ctx, timestamptz(now))
	if err != nil {
		return nil, fmt.Errorf("checkout: mark overdue: %w", err)
	}
	orders := make([]Order, len(rows))
	for i, row := range rows {
		orders[i] = toOrder(row)
	}
	return orders, nil
}

func (r *PostgresRepository) OrderByFeeRef(ctx context.Context, provider payment.Provider, ref string) (Order, error) {
	row, err := r.q.GetOrderByFeeRef(ctx, dbgen.GetOrderByFeeRefParams{Provider: text(string(provider)), Ref: text(ref)})
	if err != nil {
		return Order{}, notFound(err, "order by fee ref")
	}
	return toOrder(row), nil
}

func (r *PostgresRepository) StartFee(ctx context.Context, id string, fee Fee, now time.Time) (Order, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return Order{}, err
	}
	row, err := r.q.StartOrderFee(ctx, dbgen.StartOrderFeeParams{
		FeeMinor:    pgtype.Int8{Int64: fee.Amount.Amount, Valid: true},
		FeeCurrency: dbgen.NullCurrencyCode{CurrencyCode: dbgen.CurrencyCode(fee.Amount.Currency), Valid: true},
		Provider:    text(string(fee.Provider)), Ref: text(fee.Ref), RedirectUrl: text(fee.RedirectURL),
		Now: timestamptz(now), ExpiredBefore: timestamptz(now.Add(-ChargeExpiry)), ID: uid,
	})
	if err != nil {
		return Order{}, conflict(err, "start fee")
	}
	return toOrder(row), nil
}

func (r *PostgresRepository) SettleFee(ctx context.Context, provider payment.Provider, ref string, status FeeStatus, now time.Time) (Order, error) {
	row, err := r.q.SettleOrderFee(ctx, dbgen.SettleOrderFeeParams{
		FeeStatus: dbgen.FeeStatus(status), Now: timestamptz(now), Provider: text(string(provider)), Ref: text(ref),
	})
	if err != nil {
		return Order{}, notFound(err, "settle fee")
	}
	return toOrder(row), nil
}

func (r *PostgresRepository) RefundFee(ctx context.Context, provider payment.Provider, ref string, now time.Time) (Order, error) {
	row, err := r.q.RefundOrderFee(ctx, dbgen.RefundOrderFeeParams{
		Now: timestamptz(now), Provider: text(string(provider)), Ref: text(ref),
	})
	if err != nil {
		return Order{}, notFound(err, "refund fee")
	}
	return toOrder(row), nil
}

func (r *PostgresRepository) RefundsDue(ctx context.Context) ([]Order, error) {
	rows, err := r.q.ListRefundsDue(ctx)
	if err != nil {
		return nil, fmt.Errorf("checkout: refunds due: %w", err)
	}
	orders := make([]Order, len(rows))
	for i, row := range rows {
		orders[i] = toOrder(row)
	}
	return orders, nil
}

func (r *PostgresRepository) SettleLateFee(ctx context.Context, id string, fee Fee, now time.Time) (Order, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return Order{}, err
	}
	row, err := r.q.SettleLateOrderFee(ctx, dbgen.SettleLateOrderFeeParams{
		FeeMinor:    pgtype.Int8{Int64: fee.Amount.Amount, Valid: true},
		FeeCurrency: dbgen.NullCurrencyCode{CurrencyCode: dbgen.CurrencyCode(fee.Amount.Currency), Valid: true},
		Provider:    text(string(fee.Provider)), Ref: text(fee.Ref), Now: timestamptz(now), ID: uid,
	})
	if err != nil {
		return Order{}, conflict(err, "settle late fee")
	}
	return toOrder(row), nil
}

func (r *PostgresRepository) SetStep(ctx context.Context, id string, role Role, n int, done bool, now time.Time) (Order, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return Order{}, err
	}
	b := int16(bit(n))
	var row dbgen.Order
	if role == RoleBuyer {
		row, err = r.q.SetBuyerStep(ctx, dbgen.SetBuyerStepParams{Done: done, Bit: b, Now: timestamptz(now), ID: uid})
	} else {
		row, err = r.q.SetSellerStep(ctx, dbgen.SetSellerStepParams{Done: done, Bit: b, Now: timestamptz(now), ID: uid})
	}
	if err != nil {
		return Order{}, conflict(err, "set step")
	}
	return toOrder(row), nil
}

func (r *PostgresRepository) Confirm(ctx context.Context, id string, role Role, now time.Time) (Order, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return Order{}, err
	}
	var row dbgen.Order
	if role == RoleBuyer {
		row, err = r.q.ConfirmBuyer(ctx, dbgen.ConfirmBuyerParams{Now: timestamptz(now), ID: uid})
	} else {
		row, err = r.q.ConfirmSeller(ctx, dbgen.ConfirmSellerParams{Now: timestamptz(now), ID: uid})
	}
	if err != nil {
		return Order{}, conflict(err, "confirm")
	}
	return toOrder(row), nil
}

func (r *PostgresRepository) Complete(ctx context.Context, id string, now time.Time) (Order, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return Order{}, err
	}
	row, err := r.q.CompleteOrder(ctx, dbgen.CompleteOrderParams{Now: timestamptz(now), ID: uid})
	if err != nil {
		return Order{}, conflict(err, "complete")
	}
	return toOrder(row), nil
}

// toDetails converts the joined row. Both details queries return the same columns, so
// GetOrderDetailsRow converts to GetOrderDetailsByAuctionRow directly (identical field lists).
func toDetails(row dbgen.GetOrderDetailsByAuctionRow) Details {
	return Details{
		Order: toOrder(row.Order), ListingTitle: row.ListingTitle, CategoryID: row.CategoryID,
		Buyer:  Contact{Email: row.BuyerEmail, Phone: row.BuyerPhone},
		Seller: Contact{Email: row.SellerEmail, Phone: row.SellerPhone},
	}
}

func toOrder(row dbgen.Order) Order {
	o := Order{
		ID: row.ID.String(), AuctionID: row.AuctionID.String(), ListingID: row.ListingID.String(),
		BuyerID: row.BuyerID.String(), SellerID: row.SellerID.String(),
		Price:  money.Money{Amount: row.PriceMinor, Currency: money.Currency(row.Currency)},
		Status: Status(row.Status),
		Fee: Fee{Status: FeeStatus(row.FeeStatus), Provider: payment.Provider(row.FeeProvider.String),
			Ref: row.FeeRef.String, RedirectURL: row.FeeRedirectUrl.String, ChargedAt: timeOf(row.FeeChargedAt),
			PaidAt: timeOf(row.FeePaidAt)},
		BuyerSteps: Steps(row.BuyerSteps), SellerSteps: Steps(row.SellerSteps),
		BuyerConfirmedAt: timeOf(row.BuyerConfirmedAt), SellerConfirmedAt: timeOf(row.SellerConfirmedAt),
		DeadlineAt: timeOf(row.DeadlineAt), CreatedAt: timeOf(row.CreatedAt), CompletedAt: timeOf(row.CompletedAt),
		CancelledAt: timeOf(row.CancelledAt),
		OverdueAt:   timeOf(row.OverdueAt),
	}
	if row.FeeMinor.Valid {
		o.Fee.Amount = money.Money{Amount: row.FeeMinor.Int64, Currency: money.Currency(row.FeeCurrency.CurrencyCode)}
	}
	return o
}

// notFound maps "no row" to ErrNotFound and wraps anything else.
func notFound(err error, op string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("checkout: %s: %w", op, err)
}

// conflict maps "no row" from a conditional update to ErrConflict: the order exists (the
// facade read it) but is no longer in a state that allows the change.
func conflict(err error, op string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	return fmt.Errorf("checkout: %s: %w", op, err)
}

func timestamptz(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

// timeOf returns the zero time for NULL.
func timeOf(t pgtype.Timestamptz) time.Time {
	if !t.Valid {
		return time.Time{}
	}
	return t.Time.UTC()
}

// parseUUID converts an ID into pgx's type. A malformed ID can't be in the table: ErrNotFound.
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

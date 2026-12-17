// Package checkout completes a sale after the auction (the platform connects buyer and seller;
// the car is paid between them, outside the platform). CheckoutFacade is the module's one
// entry point (the Facade pattern): behind it, an order is created when an auction is won, the
// buyer pays the platform's buyer fee through a payment provider, both parties' contacts are
// revealed once the fee is paid, both work through a sale checklist, and when both confirm the
// handover the auction is sold.
package checkout

import (
	"context"
	"errors"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// Status is where an order is. Stored in orders.status (enum order_status).
//
//	awaiting_fee → (buyer fee paid) → in_progress → (both confirmed) → completed
//	awaiting_fee, in_progress → (the buyer backed out, or a moderator closed the deal) → cancelled
type Status string

const (
	StatusAwaitingFee Status = "awaiting_fee"
	StatusInProgress  Status = "in_progress"
	StatusCompleted   Status = "completed"
	StatusCancelled   Status = "cancelled" // the buyer backed out or the deal was closed; contacts hidden
)

// FeeStatus is where the buyer fee is. Stored in orders.fee_status (enum fee_status).
//
//	unpaid → pending → paid
//	                 → failed → pending (a new charge) → …
//	                 → refunded (paid after the order was cancelled, given back)
//	paid → refund_due (a moderator closed the deal) → refunded
//
// A buyer who backs out doesn't get the fee back: it stays paid.
type FeeStatus string

const (
	FeeUnpaid    FeeStatus = "unpaid"
	FeePending   FeeStatus = "pending"
	FeePaid      FeeStatus = "paid"
	FeeFailed    FeeStatus = "failed"
	FeeRefundDue FeeStatus = "refund_due" // owed to the buyer; RefundJob retries until it is done
	FeeRefunded  FeeStatus = "refunded"
)

// Role is which side of the sale the caller is on.
type Role string

const (
	RoleBuyer  Role = "buyer"
	RoleSeller Role = "seller"
)

// ChecklistSteps is how many steps each side ticks before confirming. The confirmation is the
// fifth step of the design's checklist (docs/design.md, "Checklist").
const ChecklistSteps = 4

// DealDeadline is how long the parties have to complete the sale (design: 7 days).
const DealDeadline = 7 * 24 * time.Hour

// ChargeExpiry is how long a pending fee charge is kept. After it, the buyer may start a new
// one (payment pages and QR codes expire; the mock gateways also forget charges on restart).
const ChargeExpiry = 30 * time.Minute

// Steps is a checklist as bits: step n (1–4) is bit n-1. Stored in orders.*_steps.
type Steps uint8

// AllSteps has the four steps done.
const AllSteps Steps = 1<<ChecklistSteps - 1

// Done reports whether step n (1–4) is ticked.
func (s Steps) Done(n int) bool { return n >= 1 && n <= ChecklistSteps && s&bit(n) != 0 }

// Count is how many steps are ticked.
func (s Steps) Count() int {
	n := 0
	for i := 1; i <= ChecklistSteps; i++ {
		if s.Done(i) {
			n++
		}
	}
	return n
}

// List returns the steps in order, true = done.
func (s Steps) List() []bool {
	out := make([]bool, ChecklistSteps)
	for i := range out {
		out[i] = s.Done(i + 1)
	}
	return out
}

// bit is step n's bit.
func bit(n int) Steps { return 1 << (n - 1) }

// Fee is the buyer fee's charge. Zero values until a charge is started.
type Fee struct {
	Status      FeeStatus
	Amount      money.Money // as charged: EUR, or MDL for a provider that takes only lei
	Provider    payment.Provider
	Ref         string    // the provider's payment ID
	RedirectURL string    // where the buyer pays
	ChargedAt   time.Time // when this charge started
	PaidAt      time.Time
}

// Order is one sale being completed: one per won auction.
type Order struct {
	ID        string
	AuctionID string
	ListingID string
	BuyerID   string
	SellerID  string
	Price     money.Money // the sale price, in the listing's currency
	Status    Status
	Fee       Fee

	BuyerSteps, SellerSteps             Steps
	BuyerConfirmedAt, SellerConfirmedAt time.Time // zero until confirmed

	DeadlineAt  time.Time
	CreatedAt   time.Time
	CompletedAt time.Time // zero until completed
	CancelledAt time.Time // zero unless the buyer backed out or the deal was closed
	OverdueAt   time.Time // zero until the overdue job flagged it (open past DeadlineAt)
}

// RoleOf returns the user's role in the order, or false if they are not a party to it.
func (o Order) RoleOf(userID string) (Role, bool) {
	switch userID {
	case o.BuyerID:
		return RoleBuyer, true
	case o.SellerID:
		return RoleSeller, true
	}
	return "", false
}

// stepsOf and confirmedAt read one side's checklist.
func (o Order) stepsOf(r Role) Steps {
	if r == RoleBuyer {
		return o.BuyerSteps
	}
	return o.SellerSteps
}

func (o Order) confirmedAt(r Role) time.Time {
	if r == RoleBuyer {
		return o.BuyerConfirmedAt
	}
	return o.SellerConfirmedAt
}

// bothConfirmed reports whether the sale can close.
func (o Order) bothConfirmed() bool {
	return !o.BuyerConfirmedAt.IsZero() && !o.SellerConfirmedAt.IsZero()
}

// other is the opposite side.
func other(r Role) Role {
	if r == RoleBuyer {
		return RoleSeller
	}
	return RoleBuyer
}

// Contact is how to reach a party. Users have no name field: email and the verified phone.
type Contact struct {
	Email string
	Phone string
}

// Details is an order with what the checkout page shows around it, as the repository reads it.
// Both contacts are always loaded; the facade decides what a caller may see.
type Details struct {
	Order
	ListingTitle string
	CategoryID   int32
	Buyer        Contact
	Seller       Contact
}

// View is an order as one party sees it.
type View struct {
	Order          Order
	Role           Role
	ListingTitle   string
	Steps          Steps     // the caller's checklist
	ConfirmedAt    time.Time // the caller's confirmation
	OtherSteps     int       // how many steps the other party has done
	OtherConfirmed bool
	// Contact is the other party's, shown once the buyer fee is paid; nil before.
	Contact *Contact
	// FeeQuote is what the buyer fee will be (EUR), shown to the buyer while it is unpaid or
	// failed. Zero when it couldn't be calculated (exchange rates unavailable).
	FeeQuote money.Money
}

// Repository stores orders. PostgresRepository is the real one; facade tests use a fake.
type Repository interface {
	// CreateOrder inserts the order for o.AuctionID, or returns its open one: an auction has
	// one open order, and a repeated AuctionWon changes nothing. After a cancellation a new
	// AuctionWon (a second-chance buyer) gets a new order.
	CreateOrder(ctx context.Context, o Order) (Order, error)
	// Details and DetailsByAuction return ErrNotFound for an unknown order.
	Details(ctx context.Context, id string) (Details, error)
	// DetailsByAuction is the newest order of the auction that userID is a party to.
	DetailsByAuction(ctx context.Context, auctionID, userID string) (Details, error)
	// OrderByFeeRef finds the order whose charge has this provider ID; ErrNotFound if none.
	OrderByFeeRef(ctx context.Context, provider payment.Provider, ref string) (Order, error)
	// StartFee records a new pending charge (charged at now) while the fee is unpaid or failed,
	// or replacing a pending charge started before now - ChargeExpiry. ErrConflict otherwise.
	StartFee(ctx context.Context, id string, fee Fee, now time.Time) (Order, error)
	// SettleFee marks a pending charge paid (the order opens) or failed. ErrNotFound if there
	// is no pending charge with this ID, or if it would mark a cancelled order's charge paid.
	SettleFee(ctx context.Context, provider payment.Provider, ref string, status FeeStatus, now time.Time) (Order, error)
	// RefundFee marks the fee of a cancelled order refunded: the facade gave back a charge paid
	// after the cancellation (pending) or a fee that was owed back (refund_due). ErrNotFound if
	// there is no such charge.
	RefundFee(ctx context.Context, provider payment.Provider, ref string, now time.Time) (Order, error)
	// RefundsDue returns the orders whose fee is refund_due, the oldest cancellation first.
	RefundsDue(ctx context.Context) ([]Order, error)
	// SettleLateFee records fee (a replaced charge the buyer paid after all) as the order's paid
	// fee, opening the order like SettleFee. ErrConflict if the fee is paid already or the order
	// is cancelled.
	SettleLateFee(ctx context.Context, id string, fee Fee, now time.Time) (Order, error)
	// SetStep ticks or clears step n of role's checklist, while the order is in progress and
	// role hasn't confirmed. Confirm records role's confirmation once its four steps are done.
	// Complete closes an order both confirmed. All three return ErrConflict when the order is
	// no longer in a state that allows it (changed between the facade's read and the write).
	SetStep(ctx context.Context, id string, role Role, n int, done bool, now time.Time) (Order, error)
	Confirm(ctx context.Context, id string, role Role, now time.Time) (Order, error)
	Complete(ctx context.Context, id string, now time.Time) (Order, error)
	// Cancel cancels buyerID's open order for the auction (awaiting_fee or in_progress);
	// ErrConflict if there is none.
	Cancel(ctx context.Context, auctionID, buyerID string, now time.Time) (Order, error)
	// CancelOpen cancels the auction's open order, whoever the buyer, and marks a paid fee
	// refund_due in the same write; no open order is fine.
	CancelOpen(ctx context.Context, auctionID string, now time.Time) error
	// OrderBuyers returns the buyer of each auction's order that isn't cancelled, by auction ID.
	// An auction without one is not in the map.
	OrderBuyers(ctx context.Context, auctionIDs []string) (map[string]string, error)
	// OpenOrders returns every order still being completed (awaiting_fee or in_progress), oldest
	// first.
	OpenOrders(ctx context.Context) ([]Order, error)
	// CompletedPurchases counts buyerID's completed orders as the buyer.
	CompletedPurchases(ctx context.Context, buyerID string) (int, error)
	// MarkOverdue flags every open order past its deadline at now (once each) and returns them.
	MarkOverdue(ctx context.Context, now time.Time) ([]Order, error)
}

// FeeCalculator is the platform's fee schedule (catalog.Service.SaleFee, the Strategy per
// category): the buyer fee on a sale price in EUR.
type FeeCalculator interface {
	SaleFee(ctx context.Context, categoryID int32, priceEUR money.Money) (money.Money, error)
}

// Converter converts amounts with the official exchange rates (money.Converter).
type Converter interface {
	Convert(ctx context.Context, m money.Money, to money.Currency) (money.Money, error)
}

// Sales is the auction side of the deal (auction.Service): Sell closes it once the deal is done
// (AwaitingCompletion → Sold, publishes AuctionSold), refusing a buyer or price that isn't the
// auction's current deal (auction.ErrNotParty, auction.ErrInvalid); BuyerBackOut records that the buyer
// withdrew (AwaitingCompletion → BuyerBackedOut, publishes BuyerBackedOut).
type Sales interface {
	Sell(ctx context.Context, auctionID, buyerID string, price money.Money) error
	BuyerBackOut(ctx context.Context, auctionID, buyerID string) error
}

var (
	ErrNotFound = errors.New("checkout: order not found")
	// ErrConflict: the order changed in a way that no longer allows the action; reload it.
	ErrConflict         = errors.New("checkout: order changed, reload it")
	ErrFeeNotPaid       = errors.New("checkout: the buyer fee is not paid")
	ErrFeeAlreadyPaid   = errors.New("checkout: the buyer fee is already paid")
	ErrNotBuyer         = errors.New("checkout: only the buyer pays the fee")
	ErrStepsIncomplete  = errors.New("checkout: finish the checklist before confirming")
	ErrAlreadyConfirmed = errors.New("checkout: already confirmed")
	ErrCompleted        = errors.New("checkout: the sale is completed")
	// ErrCancelled: the buyer backed out of this order.
	ErrCancelled = errors.New("checkout: the order is cancelled")
	// ErrInvalidWebhook: a payment callback failed verification (signature or format).
	ErrInvalidWebhook = errors.New("checkout: invalid payment webhook")
)

// ValidationError maps request fields to problems, like the other modules.
type ValidationError map[string]string

func (e ValidationError) Error() string { return "checkout: invalid request" }

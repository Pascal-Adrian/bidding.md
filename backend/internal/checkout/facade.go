package checkout

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// CheckoutFacade is the one entry point for completing a sale (the Facade pattern). The HTTP
// handler and the event subscriber only call its methods; behind each one it coordinates the
// subsystems in the right order:
//
//   - Repository: the order, both checklists, the parties' contacts (orders table).
//   - FeeCalculator: the buyer fee from the category's fee Strategy (catalog).
//   - Converter: the sale price to EUR, and the fee to lei for MDL-only providers (money).
//   - payment.Providers: the provider family that charges the fee and verifies its webhook
//     (payment, an Abstract Factory).
//   - Sales: closing the auction when both parties confirm (auction, State: → Sold).
//
// None of the callers knows these subsystems or the order of the calls.
type CheckoutFacade struct {
	orders   Repository
	fees     FeeCalculator
	rates    Converter
	payments payment.Providers
	sales    Sales
	logger   *slog.Logger
	now      func() time.Time // time.Now; tests replace it
}

// NewCheckoutFacade wires the facade to its subsystems.
func NewCheckoutFacade(orders Repository, fees FeeCalculator, rates Converter, payments payment.Providers,
	sales Sales, logger *slog.Logger) *CheckoutFacade {
	return &CheckoutFacade{orders: orders, fees: fees, rates: rates, payments: payments, sales: sales,
		logger: logger, now: time.Now}
}

// Start opens the checkout for a won auction: one order with both checklists empty and the
// buyer fee unpaid, due in DealDeadline. Called for every AuctionWon (events.go); a repeated
// event returns the existing order.
func (f *CheckoutFacade) Start(ctx context.Context, e auction.AuctionWon) (Order, error) {
	if e.BuyerID == "" || e.AuctionID == "" || e.ListingID == "" || e.SellerID == "" || e.Amount.Amount <= 0 {
		return Order{}, fmt.Errorf("checkout: incomplete AuctionWon for auction %q", e.AuctionID)
	}
	now := f.now().UTC()
	return f.orders.CreateOrder(ctx, Order{
		AuctionID: e.AuctionID, ListingID: e.ListingID, BuyerID: e.BuyerID, SellerID: e.SellerID,
		Price: e.Amount, Status: StatusAwaitingFee, Fee: Fee{Status: FeeUnpaid},
		DeadlineAt: e.At.UTC().Add(DealDeadline), CreatedAt: now,
	})
}

// Order returns the checkout of an auction as the caller sees it. Someone who isn't the buyer
// or the seller gets ErrNotFound, as if there were no order.
func (f *CheckoutFacade) Order(ctx context.Context, auctionID, userID string) (View, error) {
	d, err := f.orders.DetailsByAuction(ctx, auctionID, userID)
	if err != nil {
		return View{}, err
	}
	role, ok := d.RoleOf(userID)
	if !ok {
		return View{}, ErrNotFound
	}
	return f.view(ctx, d, role), nil
}

// PayFee starts the buyer fee's charge with provider and returns it; the buyer pays on
// Fee.RedirectURL and the provider's webhook settles it (HandleWebhook). The fee is the
// category's fee on the sale price in EUR; a provider that takes only lei is charged the same
// fee converted to MDL. A charge still pending is returned as it is, so a double click doesn't
// start a second payment; after ChargeExpiry it is replaced by a new one.
func (f *CheckoutFacade) PayFee(ctx context.Context, orderID, userID string, provider payment.Provider) (Fee, error) {
	d, role, err := f.load(ctx, orderID, userID)
	if err != nil {
		return Fee{}, err
	}
	if role != RoleBuyer {
		return Fee{}, ErrNotBuyer
	}
	if d.Status == StatusCancelled {
		return Fee{}, ErrCancelled
	}
	switch d.Fee.Status {
	case FeePaid:
		return Fee{}, ErrFeeAlreadyPaid
	case FeePending:
		if f.now().Before(d.Fee.ChargedAt.Add(ChargeExpiry)) {
			return d.Fee, nil
		}
	}
	factory, err := f.payments.Get(provider)
	if err != nil {
		return Fee{}, ValidationError{"provider": fmt.Sprintf("must be one of %v", f.payments.Names())}
	}
	fee, err := f.feeEUR(ctx, d)
	if err != nil {
		return Fee{}, err
	}

	processor := factory.NewProcessor()
	req := payment.ChargeRequest{OrderID: d.ID, Amount: fee, Description: "Buyer fee: " + d.ListingTitle,
		ReturnURL: "/auctions/" + d.AuctionID + "/complete"}
	charge, err := processor.Charge(ctx, req)
	if errors.Is(err, payment.ErrUnsupportedCurrency) { // Paynet, MIA: lei only
		if req.Amount, err = f.rates.Convert(ctx, fee, money.MDL); err != nil {
			return Fee{}, fmt.Errorf("checkout: buyer fee in MDL: %w", err)
		}
		charge, err = processor.Charge(ctx, req)
	}
	if err != nil {
		return Fee{}, fmt.Errorf("checkout: charge the buyer fee: %w", err)
	}

	o, err := f.orders.StartFee(ctx, d.ID, Fee{Status: FeePending, Amount: charge.Amount, Provider: provider,
		Ref: charge.ProviderRef, RedirectURL: charge.RedirectURL}, f.now().UTC())
	if err != nil {
		return Fee{}, err
	}
	return o.Fee, nil
}

// HandleWebhook verifies a provider's callback with that provider's verifier and settles the
// charge it is about. Callbacks for unknown, already settled or mismatching charges are logged
// and ignored (nil), so the provider stops resending them. A callback that fails verification
// is ErrInvalidWebhook.
func (f *CheckoutFacade) HandleWebhook(ctx context.Context, provider payment.Provider, header http.Header, body []byte) error {
	factory, err := f.payments.Get(provider)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidWebhook, err)
	}
	ev, err := factory.NewWebhookVerifier().Verify(header, body)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidWebhook, err)
	}
	log := f.logger.With("provider", provider, "ref", ev.ProviderRef)

	o, err := f.orders.OrderByFeeRef(ctx, provider, ev.ProviderRef)
	if errors.Is(err, ErrNotFound) {
		log.WarnContext(ctx, "payment webhook for an unknown charge, ignored")
		return nil
	}
	if err != nil {
		return err
	}
	if ev.OrderID != o.ID || ev.Amount != o.Fee.Amount {
		log.ErrorContext(ctx, "payment webhook doesn't match the charge, ignored",
			"order", o.ID, "webhookOrder", ev.OrderID, "amount", ev.Amount, "charged", o.Fee.Amount)
		return nil
	}
	if o.Fee.Status != FeePending {
		return nil // a repeated callback
	}
	status := FeeFailed
	if ev.Status == payment.StatusSucceeded {
		status = FeePaid
	}
	if _, err := f.orders.SettleFee(ctx, provider, ev.ProviderRef, status, f.now().UTC()); err != nil && !errors.Is(err, ErrNotFound) {
		return err // ErrNotFound: a concurrent callback settled it first
	}
	log.InfoContext(ctx, "buyer fee settled", "order", o.ID, "status", status)
	return nil
}

// SetStep ticks (done) or clears step n (1–4) of the caller's checklist.
func (f *CheckoutFacade) SetStep(ctx context.Context, orderID, userID string, n int, done bool) (View, error) {
	if n < 1 || n > ChecklistSteps {
		return View{}, ValidationError{"step": fmt.Sprintf("must be 1 to %d", ChecklistSteps)}
	}
	d, role, err := f.load(ctx, orderID, userID)
	if err != nil {
		return View{}, err
	}
	if err := checkOpen(d.Order); err != nil {
		return View{}, err
	}
	if !d.confirmedAt(role).IsZero() {
		return View{}, ErrAlreadyConfirmed
	}
	if d.Order, err = f.orders.SetStep(ctx, d.ID, role, n, done, f.now().UTC()); err != nil {
		return View{}, err
	}
	return f.view(ctx, d, role), nil
}

// Confirm records the caller's confirmation of the handover (checklist step 5, after steps
// 1–4). When both parties have confirmed, the facade closes the auction (Sales.Sell → Sold,
// AuctionSold) and completes the order. Confirming again is harmless, and retries the closing
// if it failed the first time.
func (f *CheckoutFacade) Confirm(ctx context.Context, orderID, userID string) (View, error) {
	d, role, err := f.load(ctx, orderID, userID)
	if err != nil {
		return View{}, err
	}
	if d.Status == StatusCompleted {
		return f.view(ctx, d, role), nil
	}
	if err := checkOpen(d.Order); err != nil {
		return View{}, err
	}
	if d.stepsOf(role) != AllSteps {
		return View{}, ErrStepsIncomplete
	}
	if d.confirmedAt(role).IsZero() {
		if d.Order, err = f.orders.Confirm(ctx, d.ID, role, f.now().UTC()); err != nil {
			return View{}, err
		}
	}
	if d.bothConfirmed() {
		if d.Order, err = f.complete(ctx, d.Order); err != nil {
			return View{}, err
		}
	}
	return f.view(ctx, d, role), nil
}

// complete closes the auction, then the order. Sell is idempotent on a sold auction, so after
// a failure in between the next Confirm finishes the job.
func (f *CheckoutFacade) complete(ctx context.Context, o Order) (Order, error) {
	if err := f.sales.Sell(ctx, o.AuctionID); err != nil {
		return Order{}, fmt.Errorf("checkout: close the auction: %w", err)
	}
	done, err := f.orders.Complete(ctx, o.ID, f.now().UTC())
	if errors.Is(err, ErrConflict) { // the other party's confirmation completed it at the same time
		d, err := f.orders.Details(ctx, o.ID)
		return d.Order, err
	}
	return done, err
}

// BackOut is the buyer withdrawing from the deal: the auction records it (BuyerBackedOut, so a
// moderator can offer the car to the next bidder) and the order is cancelled. The paid fee is
// kept. Backing out again returns the cancelled order.
func (f *CheckoutFacade) BackOut(ctx context.Context, orderID, userID string) (View, error) {
	d, role, err := f.load(ctx, orderID, userID)
	if err != nil {
		return View{}, err
	}
	switch {
	case role != RoleBuyer:
		return View{}, ErrNotBuyer
	case d.Status == StatusCancelled:
		return f.view(ctx, d, role), nil
	case d.Status == StatusCompleted:
		return View{}, ErrCompleted
	}
	if err := f.sales.BuyerBackOut(ctx, d.AuctionID, d.BuyerID); err != nil {
		return View{}, fmt.Errorf("checkout: back out: %w", err)
	}
	if err := f.cancel(ctx, d.AuctionID, d.BuyerID); err != nil {
		return View{}, err
	}
	if d, err = f.orders.Details(ctx, d.ID); err != nil {
		return View{}, err
	}
	return f.view(ctx, d, role), nil
}

// cancel cancels the buyer's open order; one cancelled already (the other path got there
// first) is fine.
func (f *CheckoutFacade) cancel(ctx context.Context, auctionID, buyerID string) error {
	_, err := f.orders.Cancel(ctx, auctionID, buyerID, f.now().UTC())
	if err != nil && !errors.Is(err, ErrConflict) {
		return err
	}
	return nil
}

// load reads an order and the caller's role in it; not a party = ErrNotFound.
func (f *CheckoutFacade) load(ctx context.Context, orderID, userID string) (Details, Role, error) {
	d, err := f.orders.Details(ctx, orderID)
	if err != nil {
		return Details{}, "", err
	}
	role, ok := d.RoleOf(userID)
	if !ok {
		return Details{}, "", ErrNotFound
	}
	return d, role, nil
}

// checkOpen: the checklist is only open once the fee is paid and until the sale completes.
func checkOpen(o Order) error {
	switch {
	case o.Status == StatusCompleted:
		return ErrCompleted
	case o.Status == StatusCancelled:
		return ErrCancelled
	case o.Fee.Status != FeePaid:
		return ErrFeeNotPaid
	}
	return nil
}

// feeEUR is the buyer fee: the category's fee Strategy on the sale price in EUR.
func (f *CheckoutFacade) feeEUR(ctx context.Context, d Details) (money.Money, error) {
	priceEUR, err := f.rates.Convert(ctx, d.Price, money.EUR)
	if err != nil {
		return money.Money{}, fmt.Errorf("checkout: sale price in EUR: %w", err)
	}
	fee, err := f.fees.SaleFee(ctx, d.CategoryID, priceEUR)
	if err != nil {
		return money.Money{}, fmt.Errorf("checkout: buyer fee: %w", err)
	}
	return fee, nil
}

// view is what role sees: their own checklist, the other party's progress, and the other
// party's contact once the buyer fee is paid.
func (f *CheckoutFacade) view(ctx context.Context, d Details, role Role) View {
	v := View{
		Order: d.Order, Role: role, ListingTitle: d.ListingTitle,
		Steps: d.stepsOf(role), ConfirmedAt: d.confirmedAt(role),
		OtherSteps: d.stepsOf(other(role)).Count(), OtherConfirmed: !d.confirmedAt(other(role)).IsZero(),
	}
	if d.Fee.Status == FeePaid && d.Status != StatusCancelled {
		c := d.Seller
		if role == RoleSeller {
			c = d.Buyer
		}
		v.Contact = &c
	}
	if role == RoleBuyer && d.Status == StatusAwaitingFee && (d.Fee.Status == FeeUnpaid || d.Fee.Status == FeeFailed) {
		quote, err := f.feeEUR(ctx, d)
		if err != nil {
			f.logger.WarnContext(ctx, "buyer fee quote unavailable", "order", d.ID, "err", err)
		}
		v.FeeQuote = quote
	}
	return v
}

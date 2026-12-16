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
// event returns the existing order. An open order of another buyer (the previous buyer's,
// not cancelled yet) is ErrConflict: the second-chance buyer must not inherit it.
func (f *CheckoutFacade) Start(ctx context.Context, e auction.AuctionWon) (Order, error) {
	if e.BuyerID == "" || e.AuctionID == "" || e.ListingID == "" || e.SellerID == "" || e.Amount.Amount <= 0 {
		return Order{}, fmt.Errorf("checkout: incomplete AuctionWon for auction %q", e.AuctionID)
	}
	now := f.now().UTC()
	o, err := f.orders.CreateOrder(ctx, Order{
		AuctionID: e.AuctionID, ListingID: e.ListingID, BuyerID: e.BuyerID, SellerID: e.SellerID,
		Price: e.Amount, Status: StatusAwaitingFee, Fee: Fee{Status: FeeUnpaid},
		DeadlineAt: e.At.UTC().Add(DealDeadline), CreatedAt: now,
	})
	if err != nil {
		return Order{}, err
	}
	if o.BuyerID != e.BuyerID {
		return Order{}, fmt.Errorf("%w: auction %s still has buyer %s's order %s open", ErrConflict, e.AuctionID, o.BuyerID, o.ID)
	}
	return o, nil
}

// CompletedPurchases is how many sales userID completed as the buyer. Bidding asks: the
// new-account bid limit ends with the first one.
func (f *CheckoutFacade) CompletedPurchases(ctx context.Context, userID string) (int, error) {
	return f.orders.CompletedPurchases(ctx, userID)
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
// is ErrInvalidWebhook. A paid charge that is no longer the order's (PayFee replaced it) is
// handled by settleReplaced, so a buyer who paid on an old page never loses the money. A charge
// paid after the order was cancelled is refunded (refundCancelled).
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
		return f.settleReplaced(ctx, factory, ev, log)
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
	if status == FeePaid && o.Status == StatusCancelled {
		return f.refundCancelled(ctx, factory, ev, log)
	}
	if _, err := f.orders.SettleFee(ctx, provider, ev.ProviderRef, status, f.now().UTC()); errors.Is(err, ErrNotFound) {
		// A concurrent callback settled it first, or a new charge replaced it meanwhile.
		return f.settleReplaced(ctx, factory, ev, log)
	} else if err != nil {
		return err
	}
	log.InfoContext(ctx, "buyer fee settled", "order", o.ID, "status", status)
	return nil
}

// settleReplaced handles a callback for a charge that isn't the order's current one: the
// buyer paid on a payment page whose charge PayFee has since replaced. The provider signed the
// callback, so its OrderID and Amount are what the buyer really paid for. A failed charge
// needs nothing. A paid one becomes the order's fee if the fee isn't paid yet; otherwise the
// buyer paid twice and the late charge is refunded, as is a charge paid on a cancelled order.
// A failed refund is an error, so the provider sends the callback again.
func (f *CheckoutFacade) settleReplaced(ctx context.Context, factory payment.ProviderFactory, ev payment.WebhookEvent, log *slog.Logger) error {
	if ev.Status != payment.StatusSucceeded {
		log.InfoContext(ctx, "payment webhook: a replaced charge failed, ignored", "order", ev.OrderID)
		return nil
	}
	d, err := f.orders.Details(ctx, ev.OrderID)
	if errors.Is(err, ErrNotFound) {
		log.ErrorContext(ctx, "payment webhook: paid charge for an unknown order, refund it by hand", "order", ev.OrderID, "amount", ev.Amount)
		return nil
	}
	if err != nil {
		return err
	}
	if d.Fee.Provider == ev.Provider && d.Fee.Ref == ev.ProviderRef && d.Fee.Status != FeePending {
		return nil // a repeated callback for the current charge, settled already
	}
	if d.Status == StatusCancelled { // cancelled after the read in HandleWebhook
		return f.refundCancelled(ctx, factory, ev, log)
	}
	fee := Fee{Status: FeePaid, Amount: ev.Amount, Provider: ev.Provider, Ref: ev.ProviderRef}
	_, err = f.orders.SettleLateFee(ctx, d.ID, fee, f.now().UTC())
	if err == nil {
		log.WarnContext(ctx, "buyer fee settled by a replaced charge", "order", d.ID, "amount", ev.Amount)
		return nil
	}
	if !errors.Is(err, ErrConflict) {
		return err
	}
	// The fee was paid by another charge, or the order was cancelled meanwhile: give this one back.
	refundRef, err := refund(ctx, factory, ev)
	if err != nil {
		log.ErrorContext(ctx, "payment webhook: refund of a late buyer fee failed", "order", d.ID, "amount", ev.Amount, "err", err)
		return err
	}
	log.WarnContext(ctx, "buyer fee paid twice or after a cancellation, the replaced charge was refunded",
		"order", d.ID, "amount", ev.Amount, "refund", refundRef)
	return nil
}

// refundCancelled gives back a charge paid after its order was cancelled (a moderator closed
// the deal, or the buyer backed out, while the payment page was open): the deal can't happen,
// so the platform keeps nothing. The order's pending charge is then recorded as refunded.
func (f *CheckoutFacade) refundCancelled(ctx context.Context, factory payment.ProviderFactory, ev payment.WebhookEvent, log *slog.Logger) error {
	refundRef, err := refund(ctx, factory, ev)
	if err != nil {
		log.ErrorContext(ctx, "payment webhook: refund of a cancelled order's buyer fee failed", "order", ev.OrderID, "amount", ev.Amount, "err", err)
		return err
	}
	// ErrNotFound: recorded by an earlier attempt, or not the order's current charge.
	if _, err := f.orders.RefundFee(ctx, ev.Provider, ev.ProviderRef, f.now().UTC()); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	log.WarnContext(ctx, "buyer fee paid on a cancelled order, refunded", "order", ev.OrderID, "amount", ev.Amount, "refund", refundRef)
	return nil
}

// refund gives a paid charge back in full. A refund that is too large means it was refunded
// already (a repeated callback), which is fine.
func refund(ctx context.Context, factory payment.ProviderFactory, ev payment.WebhookEvent) (string, error) {
	r, err := factory.NewRefunder().Refund(ctx, payment.RefundRequest{ProviderRef: ev.ProviderRef, Amount: ev.Amount})
	if err != nil && !errors.Is(err, payment.ErrRefundTooLarge) {
		return "", fmt.Errorf("checkout: refund a buyer fee: %w", err)
	}
	return r.RefundRef, nil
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

// complete closes the auction, then the order. Sell is idempotent on an auction sold to this
// order's buyer, so after a failure in between the next Confirm finishes the job. It refuses an
// order that isn't the auction's current deal (a stale order of a buyer who backed out).
func (f *CheckoutFacade) complete(ctx context.Context, o Order) (Order, error) {
	if err := f.sales.Sell(ctx, o.AuctionID, o.BuyerID, o.Price); err != nil {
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

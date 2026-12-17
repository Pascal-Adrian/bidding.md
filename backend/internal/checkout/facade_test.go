package checkout

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/maib"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/mia"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/paynet"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// fakeRepo keeps orders in memory and applies the same conditions as the SQL in
// db/queries/orders.sql, so the facade's handling of ErrConflict is exercised too.
type fakeRepo struct {
	mu     sync.Mutex
	orders map[string]*Order
	seq    []string // order IDs, oldest first
}

func newFakeRepo() *fakeRepo { return &fakeRepo{orders: map[string]*Order{}} }

var (
	buyerContact  = Contact{Email: "ana@example.md", Phone: "+37369111222"}
	sellerContact = Contact{Email: "ion@example.md", Phone: "+37379333444"}
)

func (r *fakeRepo) details(o Order) Details {
	return Details{Order: o, ListingTitle: "2018 Skoda Octavia", CategoryID: 3, Buyer: buyerContact, Seller: sellerContact}
}

func (r *fakeRepo) CreateOrder(_ context.Context, o Order) (Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.orders {
		if existing.AuctionID == o.AuctionID && existing.Status != StatusCancelled {
			return *existing, nil
		}
	}
	o.ID = fmt.Sprintf("order-%d", len(r.orders)+1)
	r.orders[o.ID] = &o
	r.seq = append(r.seq, o.ID)
	return o, nil
}

func (r *fakeRepo) Details(_ context.Context, id string) (Details, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.orders[id]
	if !ok {
		return Details{}, ErrNotFound
	}
	return r.details(*o), nil
}

func (r *fakeRepo) DetailsByAuction(_ context.Context, auctionID, userID string) (Details, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.seq) - 1; i >= 0; i-- { // newest first
		o := r.orders[r.seq[i]]
		if o.AuctionID == auctionID && (o.BuyerID == userID || o.SellerID == userID) {
			return r.details(*o), nil
		}
	}
	return Details{}, ErrNotFound
}

func (r *fakeRepo) Cancel(_ context.Context, auctionID, buyerID string, now time.Time) (Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o := range r.orders {
		if o.AuctionID == auctionID && o.BuyerID == buyerID &&
			(o.Status == StatusAwaitingFee || o.Status == StatusInProgress) {
			o.Status, o.CancelledAt = StatusCancelled, now
			return *o, nil
		}
	}
	return Order{}, ErrConflict
}

func (r *fakeRepo) CancelOpen(_ context.Context, auctionID string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o := range r.orders {
		if o.AuctionID == auctionID && (o.Status == StatusAwaitingFee || o.Status == StatusInProgress) {
			o.Status, o.CancelledAt = StatusCancelled, now
			if o.Fee.Status == FeePaid {
				o.Fee.Status = FeeRefundDue
			}
		}
	}
	return nil
}

func (r *fakeRepo) RefundsDue(context.Context) ([]Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var due []Order
	for _, o := range r.orders {
		if o.Fee.Status == FeeRefundDue {
			due = append(due, *o)
		}
	}
	return due, nil
}

// MarkOverdue mirrors MarkOrdersOverdue, oldest order first.
func (r *fakeRepo) CompletedPurchases(_ context.Context, buyerID string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, o := range r.orders {
		if o.BuyerID == buyerID && o.Status == StatusCompleted {
			n++
		}
	}
	return n, nil
}

func (r *fakeRepo) OpenOrders(context.Context) ([]Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var open []Order
	for _, id := range r.seq {
		if o := r.orders[id]; o.Status == StatusAwaitingFee || o.Status == StatusInProgress {
			open = append(open, *o)
		}
	}
	return open, nil
}

func (r *fakeRepo) OrderBuyers(_ context.Context, auctionIDs []string) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	buyers := map[string]string{}
	for _, o := range r.orders {
		if slices.Contains(auctionIDs, o.AuctionID) && o.Status != StatusCancelled {
			buyers[o.AuctionID] = o.BuyerID
		}
	}
	return buyers, nil
}

func (r *fakeRepo) MarkOverdue(_ context.Context, now time.Time) ([]Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Order
	for _, id := range r.seq {
		o := r.orders[id]
		if (o.Status == StatusAwaitingFee || o.Status == StatusInProgress) && o.OverdueAt.IsZero() && !o.DeadlineAt.After(now) {
			o.OverdueAt = now
			out = append(out, *o)
		}
	}
	return out, nil
}

func (r *fakeRepo) OrderByFeeRef(_ context.Context, p payment.Provider, ref string) (Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o := range r.orders {
		if o.Fee.Provider == p && o.Fee.Ref == ref {
			return *o, nil
		}
	}
	return Order{}, ErrNotFound
}

// change runs fn on the stored order if allowed(order); otherwise ErrConflict.
func (r *fakeRepo) change(id string, allowed func(*Order) bool, fn func(*Order)) (Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.orders[id]
	if !ok || !allowed(o) {
		return Order{}, ErrConflict
	}
	fn(o)
	return *o, nil
}

func (r *fakeRepo) StartFee(_ context.Context, id string, fee Fee, now time.Time) (Order, error) {
	return r.change(id, func(o *Order) bool {
		return o.Status == StatusAwaitingFee && (o.Fee.Status == FeeUnpaid || o.Fee.Status == FeeFailed ||
			(o.Fee.Status == FeePending && o.Fee.ChargedAt.Before(now.Add(-ChargeExpiry))))
	}, func(o *Order) { fee.ChargedAt = now; o.Fee = fee })
}

func (r *fakeRepo) SettleFee(_ context.Context, p payment.Provider, ref string, status FeeStatus, now time.Time) (Order, error) {
	o, err := r.OrderByFeeRef(context.Background(), p, ref)
	if err != nil {
		return Order{}, err
	}
	o, err = r.change(o.ID, func(o *Order) bool {
		return o.Fee.Status == FeePending && (o.Status != StatusCancelled || status != FeePaid)
	}, func(o *Order) {
		o.Fee.Status = status
		if status == FeePaid {
			o.Fee.PaidAt = now
			if o.Status == StatusAwaitingFee {
				o.Status = StatusInProgress
			}
		}
	})
	if errors.Is(err, ErrConflict) {
		return Order{}, ErrNotFound
	}
	return o, err
}

// RefundFee mirrors RefundOrderFee.
func (r *fakeRepo) RefundFee(_ context.Context, p payment.Provider, ref string, _ time.Time) (Order, error) {
	o, err := r.OrderByFeeRef(context.Background(), p, ref)
	if err != nil {
		return Order{}, err
	}
	o, err = r.change(o.ID, func(o *Order) bool {
		return (o.Fee.Status == FeePending || o.Fee.Status == FeeRefundDue) && o.Status == StatusCancelled
	},
		func(o *Order) { o.Fee.Status = FeeRefunded })
	if errors.Is(err, ErrConflict) {
		return Order{}, ErrNotFound
	}
	return o, err
}

// SettleLateFee mirrors SettleLateOrderFee.
func (r *fakeRepo) SettleLateFee(_ context.Context, id string, fee Fee, now time.Time) (Order, error) {
	return r.change(id, func(o *Order) bool { return o.Fee.Status != FeePaid && o.Status != StatusCancelled }, func(o *Order) {
		if o.Fee.ChargedAt.IsZero() {
			o.Fee.ChargedAt = now
		}
		chargedAt := o.Fee.ChargedAt
		o.Fee = fee
		o.Fee.Status, o.Fee.ChargedAt, o.Fee.PaidAt = FeePaid, chargedAt, now
		if o.Status == StatusAwaitingFee {
			o.Status = StatusInProgress
		}
	})
}

func (r *fakeRepo) SetStep(_ context.Context, id string, role Role, n int, done bool, _ time.Time) (Order, error) {
	return r.change(id, func(o *Order) bool {
		return o.Status == StatusInProgress && o.confirmedAt(role).IsZero()
	}, func(o *Order) {
		steps := &o.BuyerSteps
		if role == RoleSeller {
			steps = &o.SellerSteps
		}
		if done {
			*steps |= bit(n)
		} else {
			*steps &^= bit(n)
		}
	})
}

func (r *fakeRepo) Confirm(_ context.Context, id string, role Role, now time.Time) (Order, error) {
	return r.change(id, func(o *Order) bool {
		return o.Status == StatusInProgress && o.stepsOf(role) == AllSteps
	}, func(o *Order) {
		if role == RoleBuyer && o.BuyerConfirmedAt.IsZero() {
			o.BuyerConfirmedAt = now
		}
		if role == RoleSeller && o.SellerConfirmedAt.IsZero() {
			o.SellerConfirmedAt = now
		}
	})
}

func (r *fakeRepo) Complete(_ context.Context, id string, now time.Time) (Order, error) {
	return r.change(id, func(o *Order) bool {
		return o.Status == StatusInProgress && o.bothConfirmed()
	}, func(o *Order) { o.Status, o.CompletedAt = StatusCompleted, now })
}

// carFees is catalog's real cars fee Strategy (3 %, €50–€500), so the fee is what production
// charges.
type carFees struct{}

func (carFees) SaleFee(_ context.Context, _ int32, priceEUR money.Money) (money.Money, error) {
	return catalog.PercentFee{BasisPoints: 300, Min: 5000, Max: 50000}.Fee(priceEUR)
}

// fixedRates converts with BNM's rates of 08.12.2026 (1 EUR = 20.1169 lei, 1 USD = 18.5060 lei).
type fixedRates struct{ err error }

func (f fixedRates) Convert(_ context.Context, m money.Money, to money.Currency) (money.Money, error) {
	if f.err != nil {
		return money.Money{}, f.err
	}
	return money.ExchangeRates{MDLPer: map[money.Currency]money.Rate{
		money.EUR: {Num: 201169, Den: 10000}, money.USD: {Num: 185060, Den: 10000}}}.Convert(m, to)
}

type fakeSales struct {
	sold      []string
	backedOut []string // auction/buyer
	err       error
}

func (s *fakeSales) BuyerBackOut(_ context.Context, auctionID, buyerID string) error {
	if s.err != nil {
		return s.err
	}
	s.backedOut = append(s.backedOut, auctionID+"/"+buyerID)
	return nil
}

func (s *fakeSales) Sell(_ context.Context, auctionID, buyerID string, _ money.Money) error {
	if s.err != nil {
		return s.err
	}
	s.sold = append(s.sold, auctionID+"/"+buyerID)
	return nil
}

// harness is a facade over fakes plus the real mock payment providers.
type harness struct {
	f        *CheckoutFacade
	repo     *fakeRepo
	sales    *fakeSales
	now      time.Time
	complete map[payment.Provider]func(ref string, paid bool) (http.Header, []byte, error)
}

const (
	buyerID   = "buyer-1"
	sellerID  = "seller-1"
	auctionID = "auction-1"
)

func newHarness(t *testing.T) *harness {
	t.Helper()
	secret := []byte("checkout-test-secret")
	m, p, q := maib.NewClient(secret), paynet.NewClient(secret), mia.NewClient(secret)
	providers := payment.NewProviders(maib.NewFactory(m, secret), paynet.NewFactory(p, secret), mia.NewFactory(q, secret))
	h := &harness{repo: newFakeRepo(), sales: &fakeSales{}, now: time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC),
		complete: map[payment.Provider]func(string, bool) (http.Header, []byte, error){
			payment.MAIB: m.Complete, payment.Paynet: p.Complete, payment.MIA: q.Complete}}
	h.f = NewCheckoutFacade(h.repo, carFees{}, fixedRates{}, providers, h.sales, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.f.now = func() time.Time { return h.now }
	return h
}

// won is the event for a car sold at €14,600 (fee: 3 % = €438).
func won() auction.AuctionWon {
	return auction.AuctionWon{
		Ref:     auction.Ref{AuctionID: auctionID, ListingID: "listing-1", SellerID: sellerID},
		BuyerID: buyerID, Amount: money.Money{Amount: 1_460_000, Currency: money.EUR},
		At: time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC),
	}
}

func (h *harness) start(t *testing.T) Order {
	t.Helper()
	o, err := h.f.Start(context.Background(), won())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	return o
}

// pay starts the fee with provider and settles it through the provider's signed webhook.
func (h *harness) pay(t *testing.T, orderID string, provider payment.Provider, paid bool) Fee {
	t.Helper()
	fee, err := h.f.PayFee(context.Background(), orderID, buyerID, provider)
	if err != nil {
		t.Fatalf("PayFee: %v", err)
	}
	header, body, err := h.complete[provider](fee.Ref, paid)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if err := h.f.HandleWebhook(context.Background(), provider, header, body); err != nil {
		t.Fatalf("HandleWebhook: %v", err)
	}
	return fee
}

func TestStart(t *testing.T) {
	h := newHarness(t)
	o := h.start(t)
	if o.Status != StatusAwaitingFee || o.Fee.Status != FeeUnpaid || o.BuyerID != buyerID || o.SellerID != sellerID ||
		o.Price != won().Amount || !o.DeadlineAt.Equal(won().At.Add(7*24*time.Hour)) {
		t.Errorf("Start = %+v", o)
	}
	again := h.start(t)
	if again.ID != o.ID || len(h.repo.orders) != 1 {
		t.Errorf("a repeated AuctionWon made another order: %s vs %s", again.ID, o.ID)
	}
	bad := won()
	bad.BuyerID = ""
	if _, err := h.f.Start(context.Background(), bad); err == nil {
		t.Error("AuctionWon without a buyer accepted")
	}
}

// TestContactsAfterFee: before the fee is paid nobody sees the other's contact; the buyer sees
// the fee quote; a stranger sees nothing. After the webhook says paid, both see each other.
func TestContactsAfterFee(t *testing.T) {
	h := newHarness(t)
	o := h.start(t)
	ctx := context.Background()

	bv, err := h.f.Order(ctx, auctionID, buyerID)
	if err != nil || bv.Role != RoleBuyer || bv.Contact != nil || bv.FeeQuote != (money.Money{Amount: 43_800, Currency: money.EUR}) {
		t.Fatalf("buyer before the fee: %+v, %v", bv, err)
	}
	sv, err := h.f.Order(ctx, auctionID, sellerID)
	if err != nil || sv.Role != RoleSeller || sv.Contact != nil || sv.FeeQuote.Amount != 0 {
		t.Fatalf("seller before the fee: %+v, %v", sv, err)
	}
	if _, err := h.f.Order(ctx, auctionID, "stranger"); !errors.Is(err, ErrNotFound) {
		t.Errorf("stranger: %v, want ErrNotFound", err)
	}

	h.pay(t, o.ID, payment.MAIB, true)
	bv, _ = h.f.Order(ctx, auctionID, buyerID)
	sv, _ = h.f.Order(ctx, auctionID, sellerID)
	if bv.Order.Status != StatusInProgress || bv.Contact == nil || *bv.Contact != sellerContact {
		t.Errorf("buyer after the fee: status %s, contact %+v; want the seller's", bv.Order.Status, bv.Contact)
	}
	if sv.Contact == nil || *sv.Contact != buyerContact {
		t.Errorf("seller after the fee: contact %+v, want the buyer's", sv.Contact)
	}
	if bv.FeeQuote.Amount != 0 {
		t.Errorf("quote still shown after paying: %v", bv.FeeQuote)
	}
}

// TestPayFeeProviders: the same fee through each family; MAIB is charged in EUR, the lei-only
// providers the same fee in MDL.
func TestPayFeeProviders(t *testing.T) {
	tests := []struct {
		provider payment.Provider
		want     money.Money
	}{
		{payment.MAIB, money.Money{Amount: 43_800, Currency: money.EUR}},
		{payment.Paynet, money.Money{Amount: 881_120, Currency: money.MDL}}, // €438 × 20.1169 = 8,811.20 lei
		{payment.MIA, money.Money{Amount: 881_120, Currency: money.MDL}},
	}
	for _, tt := range tests {
		t.Run(string(tt.provider), func(t *testing.T) {
			h := newHarness(t)
			o := h.start(t)
			fee := h.pay(t, o.ID, tt.provider, true)
			if fee.Status != FeePending || fee.Amount != tt.want || fee.RedirectURL == "" || fee.Provider != tt.provider {
				t.Errorf("charge = %+v, want %v pending", fee, tt.want)
			}
			d, _ := h.repo.Details(context.Background(), o.ID)
			if d.Fee.Status != FeePaid || d.Status != StatusInProgress || !d.Fee.PaidAt.Equal(h.now) {
				t.Errorf("after the webhook: fee %s, order %s", d.Fee.Status, d.Status)
			}
		})
	}
}

func TestPayFeeRules(t *testing.T) {
	h := newHarness(t)
	o := h.start(t)
	ctx := context.Background()

	if _, err := h.f.PayFee(ctx, o.ID, sellerID, payment.MAIB); !errors.Is(err, ErrNotBuyer) {
		t.Errorf("seller pays: %v, want ErrNotBuyer", err)
	}
	if _, err := h.f.PayFee(ctx, o.ID, "stranger", payment.MAIB); !errors.Is(err, ErrNotFound) {
		t.Errorf("stranger pays: %v, want ErrNotFound", err)
	}
	var verr ValidationError
	if _, err := h.f.PayFee(ctx, o.ID, buyerID, "visa"); !errors.As(err, &verr) {
		t.Errorf("unknown provider: %v, want ValidationError", err)
	}

	first, err := h.f.PayFee(ctx, o.ID, buyerID, payment.MAIB)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := h.f.PayFee(ctx, o.ID, buyerID, payment.MIA) // a double click, even with another provider
	if again.Ref != first.Ref {
		t.Errorf("a pending charge was replaced at once: %s → %s", first.Ref, again.Ref)
	}
	h.now = h.now.Add(ChargeExpiry + time.Second) // the payment page expired
	fresh, err := h.f.PayFee(ctx, o.ID, buyerID, payment.MIA)
	if err != nil || fresh.Ref == first.Ref || fresh.Provider != payment.MIA {
		t.Errorf("after ChargeExpiry: %+v, %v; want a new MIA charge", fresh, err)
	}

	// What happens when the replaced charge is paid anyway: TestReplacedChargePaid.
}

// TestReplacedChargePaid: the buyer pays on payment pages whose charges PayFee has replaced.
// A failed one changes nothing; a paid one becomes the fee; one paid after that is refunded.
func TestReplacedChargePaid(t *testing.T) {
	h := newHarness(t)
	o := h.start(t)
	ctx := context.Background()

	// Three charges, each replacing the one before after ChargeExpiry.
	var charges []Fee
	for _, p := range []payment.Provider{payment.MAIB, payment.Paynet, payment.MIA} {
		fee, err := h.f.PayFee(ctx, o.ID, buyerID, p)
		if err != nil {
			t.Fatal(err)
		}
		charges = append(charges, fee)
		h.now = h.now.Add(ChargeExpiry + time.Second)
	}
	failed, late, current := charges[0], charges[1], charges[2]
	settle := func(fee Fee, paid bool) {
		t.Helper()
		header, body, err := h.complete[fee.Provider](fee.Ref, paid)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 { // the provider resends: nothing happens twice
			if err := h.f.HandleWebhook(ctx, fee.Provider, header, body); err != nil {
				t.Fatalf("webhook for %s: %v", fee.Ref, err)
			}
		}
	}

	settle(failed, false)
	if d, _ := h.repo.Details(ctx, o.ID); d.Fee.Ref != current.Ref || d.Fee.Status != FeePending {
		t.Fatalf("after a failed replaced charge: %+v", d.Fee)
	}

	settle(late, true)
	d, _ := h.repo.Details(ctx, o.ID)
	if d.Fee.Status != FeePaid || d.Fee.Provider != late.Provider || d.Fee.Ref != late.Ref ||
		d.Fee.Amount != late.Amount || d.Status != StatusInProgress || d.Fee.PaidAt.IsZero() {
		t.Fatalf("after a paid replaced charge: order %s, fee %+v", d.Status, d.Fee)
	}

	settle(current, true) // the buyer paid twice
	_, err := h.f.payments[current.Provider].NewRefunder().Refund(ctx, payment.RefundRequest{
		ProviderRef: current.Ref, Amount: money.Money{Amount: 1, Currency: current.Amount.Currency}})
	if !errors.Is(err, payment.ErrRefundTooLarge) {
		t.Errorf("refund what is left of the second payment: %v, want ErrRefundTooLarge (refunded in full)", err)
	}
	if d, _ := h.repo.Details(ctx, o.ID); d.Fee.Ref != late.Ref || d.Fee.Status != FeePaid {
		t.Errorf("fee after the refund: %+v", d.Fee)
	}
}

// TestPaidAfterCancel: the buyer pays on a payment page opened before a moderator closed the
// deal. The fee is refunded in full and recorded as refunded, not kept; a resent callback
// changes nothing. A replaced charge paid after the cancellation is refunded too.
func TestPaidAfterCancel(t *testing.T) {
	h := newHarness(t)
	o := h.start(t)
	ctx := context.Background()
	replaced, err := h.f.PayFee(ctx, o.ID, buyerID, payment.MAIB)
	if err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(ChargeExpiry + time.Second)
	current, err := h.f.PayFee(ctx, o.ID, buyerID, payment.Paynet)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.repo.CancelOpen(ctx, auctionID, h.now); err != nil {
		t.Fatal(err)
	}

	for _, fee := range []Fee{current, replaced} {
		header, body, err := h.complete[fee.Provider](fee.Ref, true)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 { // the provider resends
			if err := h.f.HandleWebhook(ctx, fee.Provider, header, body); err != nil {
				t.Fatalf("webhook for %s: %v", fee.Ref, err)
			}
		}
		_, err = h.f.payments[fee.Provider].NewRefunder().Refund(ctx, payment.RefundRequest{
			ProviderRef: fee.Ref, Amount: money.Money{Amount: 1, Currency: fee.Amount.Currency}})
		if !errors.Is(err, payment.ErrRefundTooLarge) {
			t.Errorf("refund what is left of %s: %v, want ErrRefundTooLarge (refunded in full)", fee.Ref, err)
		}
	}
	d, _ := h.repo.Details(ctx, o.ID)
	if d.Status != StatusCancelled || d.Fee.Status != FeeRefunded || d.Fee.Ref != current.Ref || !d.Fee.PaidAt.IsZero() {
		t.Errorf("order %s, fee %+v; want cancelled with the current charge refunded", d.Status, d.Fee)
	}
}

// TestStartOtherBuyersOpenOrder: a second-chance AuctionWon while the previous buyer's order is
// still open (not cancelled yet) doesn't hand that order to the new buyer.
func TestStartOtherBuyersOpenOrder(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	e := won()
	e.BuyerID = "buyer-2"
	if _, err := h.f.Start(context.Background(), e); !errors.Is(err, ErrConflict) {
		t.Errorf("Start for another buyer: %v, want ErrConflict", err)
	}
}

func TestPayFeeRatesUnavailable(t *testing.T) {
	h := newHarness(t)
	down := errors.New("bnm down")
	h.f.rates = fixedRates{err: down}
	o := h.start(t)
	if _, err := h.f.PayFee(context.Background(), o.ID, buyerID, payment.MAIB); !errors.Is(err, down) {
		t.Errorf("PayFee without rates: %v", err)
	}
	if v, err := h.f.Order(context.Background(), auctionID, buyerID); err != nil || v.FeeQuote.Amount != 0 {
		t.Errorf("view without rates: quote %v, %v; want no quote but no error", v.FeeQuote, err)
	}
}

// TestWebhookHandling: a failed payment can be retried; forged, mismatching and repeated
// callbacks change nothing.
func TestWebhookHandling(t *testing.T) {
	h := newHarness(t)
	o := h.start(t)
	ctx := context.Background()

	h.pay(t, o.ID, payment.Paynet, false)
	if d, _ := h.repo.Details(ctx, o.ID); d.Fee.Status != FeeFailed || d.Status != StatusAwaitingFee {
		t.Fatalf("after a failed payment: fee %s, order %s", d.Fee.Status, d.Status)
	}

	fee, err := h.f.PayFee(ctx, o.ID, buyerID, payment.MAIB) // retry after the failure
	if err != nil {
		t.Fatal(err)
	}
	header, body, _ := h.complete[payment.MAIB](fee.Ref, true)

	if err := h.f.HandleWebhook(ctx, payment.Paynet, header, body); !errors.Is(err, ErrInvalidWebhook) {
		t.Errorf("MAIB callback sent to Paynet's webhook: %v, want ErrInvalidWebhook", err)
	}
	if err := h.f.HandleWebhook(ctx, "visa", header, body); !errors.Is(err, ErrInvalidWebhook) {
		t.Errorf("unknown provider: %v, want ErrInvalidWebhook", err)
	}

	// The stored charge says another amount than the signed callback: ignored, still pending.
	h.repo.orders[o.ID].Fee.Amount.Amount++
	if err := h.f.HandleWebhook(ctx, payment.MAIB, header, body); err != nil {
		t.Errorf("mismatch: %v, want ignored", err)
	}
	if d, _ := h.repo.Details(ctx, o.ID); d.Fee.Status != FeePending {
		t.Fatalf("mismatching callback settled the fee: %s", d.Fee.Status)
	}
	h.repo.orders[o.ID].Fee.Amount.Amount--

	for range 2 { // the provider resends: the second one changes nothing
		if err := h.f.HandleWebhook(ctx, payment.MAIB, header, body); err != nil {
			t.Fatal(err)
		}
	}
	if d, _ := h.repo.Details(ctx, o.ID); d.Fee.Status != FeePaid {
		t.Errorf("fee %s, want paid", d.Fee.Status)
	}
}

// TestChecklistAndConfirm: the checklist opens with the fee, confirming needs steps 1–4, and
// only the second confirmation sells the auction.
func TestChecklistAndConfirm(t *testing.T) {
	h := newHarness(t)
	o := h.start(t)
	ctx := context.Background()

	if _, err := h.f.SetStep(ctx, o.ID, buyerID, 1, true); !errors.Is(err, ErrFeeNotPaid) {
		t.Errorf("step before the fee: %v, want ErrFeeNotPaid", err)
	}
	h.pay(t, o.ID, payment.MAIB, true)

	var verr ValidationError
	if _, err := h.f.SetStep(ctx, o.ID, buyerID, 5, true); !errors.As(err, &verr) {
		t.Errorf("step 5: %v, want ValidationError (5 is the confirmation)", err)
	}
	v, err := h.f.SetStep(ctx, o.ID, buyerID, 2, true)
	if err != nil || !slices.Equal(v.Steps.List(), []bool{false, true, false, false}) {
		t.Fatalf("SetStep: %v, %v", v.Steps.List(), err)
	}
	if v, _ = h.f.SetStep(ctx, o.ID, buyerID, 2, false); v.Steps != 0 {
		t.Errorf("clearing step 2: %v", v.Steps.List())
	}
	if _, err := h.f.Confirm(ctx, o.ID, buyerID); !errors.Is(err, ErrStepsIncomplete) {
		t.Errorf("confirm too early: %v, want ErrStepsIncomplete", err)
	}

	tick := func(userID string) {
		for n := 1; n <= ChecklistSteps; n++ {
			if _, err := h.f.SetStep(ctx, o.ID, userID, n, true); err != nil {
				t.Fatalf("step %d: %v", n, err)
			}
		}
	}
	tick(buyerID)
	v, err = h.f.Confirm(ctx, o.ID, buyerID)
	if err != nil || v.ConfirmedAt.IsZero() || v.Order.Status != StatusInProgress || len(h.sales.sold) != 0 {
		t.Fatalf("buyer confirms: %+v, %v; sold %v", v, err, h.sales.sold)
	}
	if _, err := h.f.SetStep(ctx, o.ID, buyerID, 1, false); !errors.Is(err, ErrAlreadyConfirmed) {
		t.Errorf("unticking after confirming: %v, want ErrAlreadyConfirmed", err)
	}
	sv, _ := h.f.Order(ctx, auctionID, sellerID)
	if sv.OtherSteps != 4 || !sv.OtherConfirmed {
		t.Errorf("seller sees the buyer's progress %d, confirmed %t", sv.OtherSteps, sv.OtherConfirmed)
	}

	tick(sellerID)
	h.sales.err = errors.New("db down") // closing fails: the confirmation stays, retry works
	if _, err := h.f.Confirm(ctx, o.ID, sellerID); err == nil {
		t.Fatal("Confirm hid the failed closing")
	}
	h.sales.err = nil
	v, err = h.f.Confirm(ctx, o.ID, sellerID)
	if err != nil || v.Order.Status != StatusCompleted || v.Order.CompletedAt.IsZero() || !slices.Equal(h.sales.sold, []string{auctionID + "/" + buyerID}) {
		t.Fatalf("seller confirms: status %s, %v; sold %v", v.Order.Status, err, h.sales.sold)
	}
	if v, err := h.f.Confirm(ctx, o.ID, buyerID); err != nil || v.Order.Status != StatusCompleted || len(h.sales.sold) != 1 {
		t.Errorf("confirm after completion: %v, sold %v; want the view, no second sale", err, h.sales.sold)
	}
	if _, err := h.f.SetStep(ctx, o.ID, sellerID, 1, false); !errors.Is(err, ErrCompleted) {
		t.Errorf("step after completion: %v, want ErrCompleted", err)
	}
}

func TestSteps(t *testing.T) {
	var s Steps
	s |= bit(1) | bit(3)
	if !s.Done(1) || s.Done(2) || !s.Done(3) || s.Done(0) || s.Done(5) || s.Count() != 2 {
		t.Errorf("Steps %04b: Done/Count wrong", s)
	}
	if AllSteps != 15 || AllSteps.Count() != ChecklistSteps {
		t.Errorf("AllSteps = %d", AllSteps)
	}
}

// TestBackOut: the buyer withdraws; the auction is told, the order is cancelled and its
// contacts hidden again (the fee stays paid). A second-chance buyer then gets a new order,
// while the old buyer still sees their cancelled one.
func TestBackOut(t *testing.T) {
	h := newHarness(t)
	o := h.start(t)
	ctx := context.Background()
	h.pay(t, o.ID, payment.MAIB, true)

	if _, err := h.f.BackOut(ctx, o.ID, sellerID); !errors.Is(err, ErrNotBuyer) {
		t.Errorf("seller backs out: %v, want ErrNotBuyer", err)
	}
	h.sales.err = errors.New("auction refused")
	if _, err := h.f.BackOut(ctx, o.ID, buyerID); err == nil || h.repo.orders[o.ID].Status != StatusInProgress {
		t.Fatalf("auction refused: %v, order %s; want the error and the order untouched", err, h.repo.orders[o.ID].Status)
	}
	h.sales.err = nil
	v, err := h.f.BackOut(ctx, o.ID, buyerID)
	if err != nil || v.Order.Status != StatusCancelled || v.Contact != nil || v.Order.Fee.Status != FeePaid ||
		!slices.Equal(h.sales.backedOut, []string{auctionID + "/" + buyerID}) {
		t.Fatalf("BackOut: %+v, %v; auction told %v", v, err, h.sales.backedOut)
	}
	if v, err := h.f.BackOut(ctx, o.ID, buyerID); err != nil || v.Order.Status != StatusCancelled || len(h.sales.backedOut) != 1 {
		t.Errorf("backing out again: %v, auction told %v; want the cancelled order, no second call", err, h.sales.backedOut)
	}
	if _, err := h.f.SetStep(ctx, o.ID, sellerID, 1, true); !errors.Is(err, ErrCancelled) {
		t.Errorf("step on a cancelled order: %v, want ErrCancelled", err)
	}
	if _, err := h.f.PayFee(ctx, o.ID, buyerID, payment.MAIB); !errors.Is(err, ErrCancelled) {
		t.Errorf("fee on a cancelled order: %v, want ErrCancelled", err)
	}

	// The car goes to the next bidder (second-chance offer accepted: a new AuctionWon).
	e := won()
	e.BuyerID, e.Amount = "buyer-2", money.Money{Amount: 1_400_000, Currency: money.EUR}
	next, err := h.f.Start(ctx, e)
	if err != nil || next.ID == o.ID || next.BuyerID != "buyer-2" {
		t.Fatalf("Start for the second-chance buyer: %+v, %v; want a new order", next, err)
	}
	if sv, _ := h.f.Order(ctx, auctionID, sellerID); sv.Order.ID != next.ID {
		t.Errorf("seller sees order %s, want the new one %s", sv.Order.ID, next.ID)
	}
	if bv, _ := h.f.Order(ctx, auctionID, buyerID); bv.Order.ID != o.ID || bv.Order.Status != StatusCancelled {
		t.Errorf("old buyer sees %s (%s), want their cancelled order", bv.Order.ID, bv.Order.Status)
	}
}

// TestBuyerBackedOutEvent: a moderator's back-out reaches checkout as an event and cancels the
// order; the event repeated changes nothing.
func TestBuyerBackedOutEvent(t *testing.T) {
	h := newHarness(t)
	o := h.start(t)
	bus := eventbus.New(slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	if err := h.f.Subscribe(bus); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	e := auction.BuyerBackedOut{Ref: won().Ref, BuyerID: buyerID, ByModerator: true, At: h.now}
	bus.Publish(ctx, e)
	bus.Publish(ctx, e)
	if err := bus.Shutdown(ctx); err != nil { // waits for both deliveries
		t.Fatal(err)
	}
	if got := h.repo.orders[o.ID]; got.Status != StatusCancelled || !got.CancelledAt.Equal(h.now) {
		t.Errorf("order %s cancelled at %s, want cancelled now", got.Status, got.CancelledAt)
	}
}

// flakyProvider is a family whose refunds fail while down is set.
type flakyProvider struct {
	payment.ProviderFactory
	down bool
}

func (p *flakyProvider) NewRefunder() payment.Refunder {
	if p.down {
		return downRefunder{}
	}
	return p.ProviderFactory.NewRefunder()
}

type downRefunder struct{}

func (downRefunder) Refund(context.Context, payment.RefundRequest) (payment.Refund, error) {
	return payment.Refund{}, payment.ErrProvider
}

// TestClosedDealRefundsFee: a moderator closes a deal whose fee is paid. While the provider is
// down the refund stays due; the next run gives the money back in full, and runs after that
// change nothing.
func TestClosedDealRefundsFee(t *testing.T) {
	h := newHarness(t)
	provider := &flakyProvider{ProviderFactory: h.f.payments[payment.MAIB], down: true}
	h.f.payments[payment.MAIB] = provider
	o := h.start(t)
	fee := h.pay(t, o.ID, payment.MAIB, true)
	ctx := context.Background()
	bus := eventbus.New(slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	if err := h.f.Subscribe(bus); err != nil {
		t.Fatal(err)
	}
	bus.Publish(ctx, auction.AuctionUnsold{Ref: won().Ref, Reason: auction.UnsoldClosed, At: h.now})
	if err := bus.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if got := h.repo.orders[o.ID]; got.Status != StatusCancelled || got.Fee.Status != FeeRefundDue {
		t.Fatalf("provider down: order %s, fee %s; want cancelled, refund_due", got.Status, got.Fee.Status)
	}

	provider.down = false
	for range 2 {
		if err := h.f.RefundDue(ctx); err != nil {
			t.Fatal(err)
		}
		if got := h.repo.orders[o.ID]; got.Fee.Status != FeeRefunded {
			t.Fatalf("fee %s after RefundDue, want refunded", got.Fee.Status)
		}
	}
	_, err := provider.NewRefunder().Refund(ctx, payment.RefundRequest{
		ProviderRef: fee.Ref, Amount: money.Money{Amount: 1, Currency: fee.Amount.Currency}})
	if !errors.Is(err, payment.ErrRefundTooLarge) {
		t.Errorf("refund what is left of the charge: %v, want ErrRefundTooLarge (refunded in full)", err)
	}
}

// TestRefundAlreadyMade: the provider refunded the fee but recording it failed (a crash in
// between). The next run only records it.
func TestRefundAlreadyMade(t *testing.T) {
	h := newHarness(t)
	o := h.start(t)
	fee := h.pay(t, o.ID, payment.Paynet, true)
	ctx := context.Background()
	if err := h.repo.CancelOpen(ctx, auctionID, h.now); err != nil {
		t.Fatal(err)
	}
	req := payment.RefundRequest{ProviderRef: fee.Ref, Amount: fee.Amount}
	if _, err := h.f.payments[payment.Paynet].NewRefunder().Refund(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := h.f.RefundDue(ctx); err != nil {
		t.Fatal(err)
	}
	if got := h.repo.orders[o.ID]; got.Fee.Status != FeeRefunded {
		t.Errorf("fee %s, want refunded", got.Fee.Status)
	}
}

// TestAuctionUnsoldEvent: a moderator closing a deal (AuctionUnsold) cancels the open order.
func TestAuctionUnsoldEvent(t *testing.T) {
	h := newHarness(t)
	o := h.start(t)
	bus := eventbus.New(slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	if err := h.f.Subscribe(bus); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	bus.Publish(ctx, auction.AuctionUnsold{Ref: won().Ref, Reason: auction.UnsoldClosed, At: h.now})
	if err := bus.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if got := h.repo.orders[o.ID]; got.Status != StatusCancelled {
		t.Errorf("order %s after AuctionUnsold, want cancelled", got.Status)
	}
}

// overduePublisher records the published events.
type overduePublisher struct {
	mu     sync.Mutex
	events []eventbus.Event
}

func (p *overduePublisher) Publish(_ context.Context, e eventbus.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, e)
	return nil
}

// TestOverdueJob: an open order is reported once, only after its deadline; a finished or
// cancelled one never.
func TestOverdueJob(t *testing.T) {
	h := newHarness(t)
	o := h.start(t)
	pub := &overduePublisher{}
	job := NewOverdueJob(h.repo, pub, time.Minute, slog.New(slog.NewTextHandler(io.Discard, nil)))
	now := o.DeadlineAt.Add(-time.Second)
	job.now = func() time.Time { return now }
	ctx := context.Background()

	job.Sweep(ctx)
	if len(pub.events) != 0 {
		t.Fatalf("before the deadline: %v", pub.events)
	}
	now = o.DeadlineAt
	job.Sweep(ctx)
	job.Sweep(ctx) // already flagged: not again
	want := DealOverdue{OrderID: o.ID, AuctionID: auctionID, ListingID: "listing-1", BuyerID: buyerID,
		SellerID: sellerID, DeadlineAt: o.DeadlineAt, At: now}
	if len(pub.events) != 1 || pub.events[0] != want {
		t.Fatalf("events = %+v, want one %+v", pub.events, want)
	}
	if got := h.repo.orders[o.ID]; !got.OverdueAt.Equal(now) {
		t.Errorf("OverdueAt = %s", got.OverdueAt)
	}

	h.repo.orders[o.ID].Status = StatusCompleted // a finished order with the deadline long gone
	h.repo.orders[o.ID].OverdueAt = time.Time{}
	job.Sweep(ctx)
	if len(pub.events) != 1 {
		t.Errorf("completed order reported: %+v", pub.events)
	}
}

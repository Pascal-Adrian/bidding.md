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
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// fakeRepo keeps orders in memory and applies the same conditions as the SQL in
// db/queries/orders.sql, so the facade's handling of ErrConflict is exercised too.
type fakeRepo struct {
	mu     sync.Mutex
	orders map[string]*Order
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
		if existing.AuctionID == o.AuctionID {
			return *existing, nil
		}
	}
	o.ID = fmt.Sprintf("order-%d", len(r.orders)+1)
	r.orders[o.ID] = &o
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

func (r *fakeRepo) DetailsByAuction(_ context.Context, auctionID string) (Details, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o := range r.orders {
		if o.AuctionID == auctionID {
			return r.details(*o), nil
		}
	}
	return Details{}, ErrNotFound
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
		return o.Fee.Status == FeeUnpaid || o.Fee.Status == FeeFailed ||
			(o.Fee.Status == FeePending && o.Fee.ChargedAt.Before(now.Add(-ChargeExpiry)))
	}, func(o *Order) { fee.ChargedAt = now; o.Fee = fee })
}

func (r *fakeRepo) SettleFee(_ context.Context, p payment.Provider, ref string, status FeeStatus, now time.Time) (Order, error) {
	o, err := r.OrderByFeeRef(context.Background(), p, ref)
	if err != nil {
		return Order{}, err
	}
	o, err = r.change(o.ID, func(o *Order) bool { return o.Fee.Status == FeePending }, func(o *Order) {
		o.Fee.Status = status
		if status == FeePaid {
			o.Fee.PaidAt, o.Status = now, StatusInProgress
		}
	})
	if errors.Is(err, ErrConflict) {
		return Order{}, ErrNotFound
	}
	return o, err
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
	sold []string
	err  error
}

func (s *fakeSales) Sell(_ context.Context, auctionID string) error {
	if s.err != nil {
		return s.err
	}
	s.sold = append(s.sold, auctionID)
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

	// The old MAIB charge completes late: unknown now, ignored, the new charge stays pending.
	header, body, _ := h.complete[payment.MAIB](first.Ref, true)
	if err := h.f.HandleWebhook(ctx, payment.MAIB, header, body); err != nil {
		t.Errorf("late webhook: %v, want ignored", err)
	}
	header, body, _ = h.complete[payment.MIA](fresh.Ref, true)
	if err := h.f.HandleWebhook(ctx, payment.MIA, header, body); err != nil {
		t.Fatal(err)
	}
	if _, err := h.f.PayFee(ctx, o.ID, buyerID, payment.MAIB); !errors.Is(err, ErrFeeAlreadyPaid) {
		t.Errorf("paying twice: %v, want ErrFeeAlreadyPaid", err)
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
	if err != nil || v.Order.Status != StatusCompleted || v.Order.CompletedAt.IsZero() || !slices.Equal(h.sales.sold, []string{auctionID}) {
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

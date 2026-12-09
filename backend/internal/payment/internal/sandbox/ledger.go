// Package sandbox is the bookkeeping shared by the mock payment gateways (maib, paynet, mia):
// which payments exist, whether they were paid, how much was refunded. Each mock client wraps
// a Ledger in its own provider's vocabulary. Only the mocks use it; the products don't.
package sandbox

import (
	"errors"
	"fmt"
	"sync"

	"uuid"
)

// State of a payment at the fake provider.
type State int

const (
	Pending State = iota
	Paid
	Failed
)

// Payment is one payment the fake provider knows. Amounts are minor units.
type Payment struct {
	Ref      string
	OrderID  string
	Amount   int64
	Currency string
	State    State
	Refunded int64
}

var (
	ErrNotFound       = errors.New("sandbox: payment not found")
	ErrAlreadySettled = errors.New("sandbox: payment already settled")
	ErrNotPaid        = errors.New("sandbox: payment not paid")
	ErrTooMuch        = errors.New("sandbox: refund exceeds the remaining amount")
)

// Ledger is safe for concurrent use: a gateway client is shared by all requests.
type Ledger struct {
	mu       sync.Mutex
	prefix   string
	payments map[string]*Payment
}

// NewLedger returns an empty ledger whose references start with prefix ("maib-<uuid>", …).
// The ledger lives in memory, but references are random, not counted: orders keep them in
// the database, so a restarted ledger must never hand out one it gave before.
func NewLedger(prefix string) *Ledger {
	return &Ledger{prefix: prefix, payments: map[string]*Payment{}}
}

// Create records a pending payment and returns it.
func (l *Ledger) Create(orderID string, amount int64, currency string) Payment {
	l.mu.Lock()
	defer l.mu.Unlock()
	p := &Payment{Ref: l.newRef(""), OrderID: orderID, Amount: amount, Currency: currency}
	l.payments[p.Ref] = p
	return *p
}

// Settle records the customer's result: paid or failed. A payment settles once.
func (l *Ledger) Settle(ref string, paid bool) (Payment, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, ok := l.payments[ref]
	switch {
	case !ok:
		return Payment{}, ErrNotFound
	case p.State != Pending:
		return Payment{}, ErrAlreadySettled
	}
	p.State = Failed
	if paid {
		p.State = Paid
	}
	return *p, nil
}

// Refund returns amount of a paid payment and gives the refund a reference.
func (l *Ledger) Refund(ref string, amount int64) (refundRef string, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, ok := l.payments[ref]
	switch {
	case !ok:
		return "", ErrNotFound
	case p.State != Paid:
		return "", ErrNotPaid
	case amount <= 0 || amount > p.Amount-p.Refunded:
		return "", ErrTooMuch
	}
	p.Refunded += amount
	return l.newRef("r"), nil
}

// newRef returns a reference no ledger has made before: the prefix, kind ("" for a payment,
// "r" for a refund) and a random UUID.
func (l *Ledger) newRef(kind string) string {
	return fmt.Sprintf("%s-%s%s", l.prefix, kind, uuid.New())
}

package sandbox

import (
	"errors"
	"testing"
)

// A restarted ledger (a new one with the same prefix) must not repeat references: orders keep
// them in the database under a unique index.
func TestLedgerRefsSurviveRestart(t *testing.T) {
	before, after := NewLedger("maib"), NewLedger("maib")
	p1, p2 := before.Create("order-1", 100, "EUR"), after.Create("order-2", 100, "EUR")
	if p1.Ref == p2.Ref {
		t.Fatalf("both ledgers made %q", p1.Ref)
	}
	if _, err := after.Settle(p1.Ref, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("settle the other ledger's payment: %v, want ErrNotFound", err)
	}
	if _, err := before.Settle(p1.Ref, true); err != nil {
		t.Fatal(err)
	}
	r1, err1 := before.Refund(p1.Ref, 40)
	r2, err2 := before.Refund(p1.Ref, 60)
	if err1 != nil || err2 != nil || r1 == r2 || r1 == p1.Ref {
		t.Errorf("refunds %q (%v), %q (%v): want two distinct refs", r1, err1, r2, err2)
	}
}

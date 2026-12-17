package checkout

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
)

// DefaultRefundInterval is how often RefundJob retries the refunds that are still owed.
const DefaultRefundInterval = 10 * time.Minute

// RefundDue gives back every fee that is owed to a buyer (refund_due: a moderator closed the
// deal, ADR 0018) and records it as refunded. A refund that fails is logged and stays due, and
// the others go on. Running it twice, even at the same time, gives the money back once: a
// refund is always of the whole charge, so the provider refuses a second one (see refund).
func (f *CheckoutFacade) RefundDue(ctx context.Context) error {
	due, err := f.orders.RefundsDue(ctx)
	if err != nil {
		return err
	}
	for _, o := range due {
		log := f.logger.With("order", o.ID, "provider", o.Fee.Provider, "ref", o.Fee.Ref, "amount", o.Fee.Amount)
		if err := f.refundOrder(ctx, o); err != nil {
			log.ErrorContext(ctx, "checkout: refund of a closed deal's buyer fee failed, still due", "err", err)
			continue
		}
		log.InfoContext(ctx, "checkout: buyer fee of a closed deal refunded")
	}
	return nil
}

// refundOrder refunds one order's fee with its provider, then records it. In that order: if
// recording fails, the next run asks the provider again and is told it was refunded already.
func (f *CheckoutFacade) refundOrder(ctx context.Context, o Order) error {
	factory, err := f.payments.Get(o.Fee.Provider)
	if err != nil {
		return err
	}
	if _, err := refund(ctx, factory, payment.RefundRequest{ProviderRef: o.Fee.Ref, Amount: o.Fee.Amount}); err != nil {
		return err
	}
	// ErrNotFound: another run recorded it meanwhile.
	if _, err := f.orders.RefundFee(ctx, o.Fee.Provider, o.Fee.Ref, f.now().UTC()); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}

// refund gives a paid charge back in full. A refund that is too large means it was refunded
// already (a repeated callback or run), which is fine.
func refund(ctx context.Context, factory payment.ProviderFactory, req payment.RefundRequest) (string, error) {
	r, err := factory.NewRefunder().Refund(ctx, req)
	if err != nil && !errors.Is(err, payment.ErrRefundTooLarge) {
		return "", fmt.Errorf("checkout: refund a buyer fee: %w", err)
	}
	return r.RefundRef, nil
}

// RefundJob retries the refunds that failed or were interrupted. The first attempt is made as
// soon as the deal is closed (Subscribe).
type RefundJob struct {
	facade   *CheckoutFacade
	interval time.Duration
}

func NewRefundJob(facade *CheckoutFacade, interval time.Duration) *RefundJob {
	return &RefundJob{facade: facade, interval: interval}
}

// Run tries at once and then every interval, until ctx ends.
func (j *RefundJob) Run(ctx context.Context) {
	t := time.NewTicker(j.interval)
	defer t.Stop()
	for {
		if err := j.facade.RefundDue(ctx); err != nil && ctx.Err() == nil {
			j.facade.logger.ErrorContext(ctx, "checkout: refund job", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

package eventbus

import (
	"context"
	"log/slog"
	"time"
)

// DefaultRetryPauses are the pauses Retry waits before each new attempt: about four seconds
// in all, enough for a short database hiccup, short enough not to hold up the subscriber's
// queue for long.
var DefaultRetryPauses = []time.Duration{200 * time.Millisecond, time.Second, 3 * time.Second}

// Retry runs op and, while it fails, runs it again after each pause in pauses. It is for
// subscribers whose work must not be lost to a passing error: the bus delivers each event once
// and does not redeliver. op must be idempotent. Each failure before the last is logged as a
// warning (what says what failed); the last error is returned, for the bus to log. A cancelled
// ctx stops the waiting.
func Retry(ctx context.Context, logger *slog.Logger, pauses []time.Duration, what string, op func() error) error {
	err := op()
	for _, wait := range pauses {
		if err == nil {
			return nil
		}
		logger.WarnContext(ctx, what+" failed, retrying", "err", err)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
		err = op()
	}
	return err
}

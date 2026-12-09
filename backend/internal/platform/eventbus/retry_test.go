package eventbus

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestRetry(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	pauses := []time.Duration{time.Millisecond, time.Millisecond}
	boom := errors.New("boom")
	tests := []struct {
		name      string
		failFirst int // attempts that fail before one succeeds
		wantCalls int
		wantErr   error
	}{
		{"first try", 0, 1, nil},
		{"after two failures", 2, 3, nil},
		{"always failing: last error", 9, 3, boom},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			err := Retry(context.Background(), logger, pauses, "test", func() error {
				calls++
				if calls <= tt.failFirst {
					return boom
				}
				return nil
			})
			if calls != tt.wantCalls || !errors.Is(err, tt.wantErr) {
				t.Errorf("calls %d err %v, want %d %v", calls, err, tt.wantCalls, tt.wantErr)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Retry(ctx, logger, []time.Duration{time.Hour}, "test", func() error { return boom })
	if !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v, want context.Canceled", err)
	}
}

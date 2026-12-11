package imageproc

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/imageproc/imagetest"
)

// TestCleanLimited: with every slot taken (by listing photos or profile photos alike), a new
// clean waits; a cancelled request gives up; once a slot is free it runs.
func TestCleanLimited(t *testing.T) {
	data := imagetest.PNG(t, 640, 480)
	info, err := Check(data, Limits{MaxBytes: 1 << 20, MinSide: 100, MaxPixels: 1_000_000, MaxDecodedBytes: 10_000_000})
	if err != nil {
		t.Fatal(err)
	}
	for range MaxConcurrent {
		slots <- struct{}{}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, _, err := CleanLimited(ctx, data, info); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("CleanLimited with every slot taken = %v, want it to wait and give up with the context", err)
	}

	done := make(chan error, 1)
	go func() {
		_, _, err := CleanLimited(context.Background(), data, info)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("CleanLimited ran with every slot taken: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	<-slots // one upload finishes
	if err := <-done; err != nil {
		t.Fatalf("CleanLimited after a slot was freed: %v", err)
	}
	for range MaxConcurrent - 1 {
		<-slots
	}
}

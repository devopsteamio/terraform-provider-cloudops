package client

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAuditWaitDeadlinePassedToPoll(t *testing.T) {
	err := WaitFor(context.Background(), time.Millisecond, time.Millisecond, "audit", func(ctx context.Context) (WaitState, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("poll has no deadline")
		}
		<-ctx.Done()
		return WaitState{Done: true}, nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline error, got %v", err)
	}
}

func TestAuditWaitRejectsLateSuccess(t *testing.T) {
	err := WaitFor(context.Background(), time.Millisecond, time.Millisecond, "audit", func(ctx context.Context) (WaitState, error) {
		time.Sleep(10 * time.Millisecond)
		return WaitState{Done: true}, nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("accepted late success: %v", err)
	}
}

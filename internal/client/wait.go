package client

import (
	"context"
	"fmt"
	"time"
)

// WaitState is returned by a WaitFor poll function.
type WaitState struct {
	// Done ends the wait successfully.
	Done bool
	// Status is the current object status, used in timeout error messages.
	Status string
}

// WaitFor polls until poll reports Done, the context is canceled, or timeout
// elapses. Async resources (server provisioning, VM builds, volume attach,
// database creation) share this instead of hand-rolling loops.
func WaitFor(ctx context.Context, timeout, interval time.Duration, what string, poll func(ctx context.Context) (WaitState, error)) error {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last WaitState
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("waiting for %s (last status: %q): %w", what, last.Status, err)
		}
		state, err := poll(ctx)
		if ctx.Err() != nil {
			return fmt.Errorf("waiting for %s (last status: %q): %w", what, state.Status, ctx.Err())
		}
		if err != nil {
			return err
		}
		if state.Done {
			return nil
		}
		last = state
		t := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

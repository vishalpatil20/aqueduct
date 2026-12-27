package framework

import (
	"context"
	"math"
	"math/rand/v2"
	"time"
)

// Backoff computes exponential backoff durations with full jitter.
type Backoff struct {
	Base       time.Duration
	Max        time.Duration
	MaxRetries int
}

// DefaultBackoff returns conservative retry settings suitable for SaaS APIs.
func DefaultBackoff() Backoff {
	return Backoff{
		Base:       250 * time.Millisecond,
		Max:        30 * time.Second,
		MaxRetries: 4,
	}
}

// Duration returns the jittered wait time for the given zero-based attempt.
func (b Backoff) Duration(attempt int) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	base := b.Base
	if base <= 0 {
		base = 250 * time.Millisecond
	}
	maxD := b.Max
	if maxD <= 0 {
		maxD = 30 * time.Second
	}
	exp := math.Pow(2, float64(attempt))
	capD := time.Duration(float64(base) * exp)
	if capD > maxD || capD <= 0 {
		capD = maxD
	}
	return time.Duration(rand.Int64N(int64(capD) + 1))
}

// Sleep waits for d or returns ctx.Err() if the context is cancelled first.
func Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

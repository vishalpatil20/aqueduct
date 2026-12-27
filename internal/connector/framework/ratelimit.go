package framework

import (
	"context"
	"sync"
	"time"

	"github.com/vishalpatil20/aqueduct/internal/connector"
)

// RateLimiter coordinates per-source request pacing using upstream rate-limit
// headers reported by connectors.
type RateLimiter struct {
	mu      sync.Mutex
	byKey   map[string]*sourceBucket
	nowFunc func() time.Time
}

type sourceBucket struct {
	remaining int
	resetAt   time.Time
	hasState  bool
}

// NewRateLimiter creates an empty per-source rate limiter.
func NewRateLimiter() *RateLimiter {
	return &RateLimiter{
		byKey:   make(map[string]*sourceBucket),
		nowFunc: time.Now,
	}
}

// Update records the latest upstream rate-limit snapshot for a source.
func (r *RateLimiter) Update(sourceID string, rl *connector.RateLimit) {
	if rl == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byKey[sourceID] = &sourceBucket{
		remaining: rl.Remaining,
		resetAt:   rl.ResetAt,
		hasState:  true,
	}
}

// Wait blocks until the source has remaining budget or the reset window passes.
func (r *RateLimiter) Wait(ctx context.Context, sourceID string) error {
	r.mu.Lock()
	b, ok := r.byKey[sourceID]
	if !ok || !b.hasState || b.remaining > 0 {
		r.mu.Unlock()
		return nil
	}
	now := r.nowFunc()
	wait := b.resetAt.Sub(now)
	r.mu.Unlock()

	if wait <= 0 {
		return nil
	}
	// Cap single sleep so workers remain responsive and re-check context.
	if wait > 2*time.Minute {
		wait = 2 * time.Minute
	}
	return Sleep(ctx, wait)
}

// Remaining returns the last known remaining request budget for sourceID, if known.
func (r *RateLimiter) Remaining(sourceID string) (int, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.byKey[sourceID]
	if !ok || !b.hasState {
		return 0, false
	}
	return b.remaining, true
}

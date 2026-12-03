package networkrelay

import (
	"sync"
	"time"
)

const defaultPairIdleTimeout = 5 * time.Minute

// PairLimiter applies independent packet and byte token buckets per pair so a
// noisy pair cannot starve its neighbors.
type PairLimiter struct {
	mu               sync.Mutex
	maxPairs         int
	packetsPerSecond float64
	bytesPerSecond   float64
	idleTimeout      time.Duration
	now              func() time.Time
	pairs            map[string]*pairBucket
}

type pairBucket struct {
	packets    float64
	bytes      float64
	lastRefill time.Time
}

// NewPairLimiter builds a per-pair limiter. Non-positive maxPairs means the
// pair count is unbounded.
func NewPairLimiter(maxPairs, packetsPerSecond, bytesPerSecond int) *PairLimiter {
	return &PairLimiter{
		maxPairs:         maxPairs,
		packetsPerSecond: float64(packetsPerSecond),
		bytesPerSecond:   float64(bytesPerSecond),
		idleTimeout:      defaultPairIdleTimeout,
		now:              time.Now,
		pairs:            map[string]*pairBucket{},
	}
}

// Admit creates the pair bucket if capacity remains. Repeated admissions for
// the same pair are idempotent.
func (l *PairLimiter) Admit(pairID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.pruneLocked(now)
	if _, exists := l.pairs[pairID]; exists {
		return nil
	}
	if l.maxPairs > 0 && len(l.pairs) >= l.maxPairs {
		return ErrPairLimit
	}
	l.pairs[pairID] = &pairBucket{packets: l.packetsPerSecond, bytes: l.bytesPerSecond, lastRefill: now}
	return nil
}

// Take consumes one packet and size bytes for the pair or fails closed.
func (l *PairLimiter) Take(pairID string, size int) error {
	if size < 0 {
		return ErrRateLimited
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	bucket, exists := l.pairs[pairID]
	if !exists {
		return ErrPairLimit
	}
	l.refillLocked(bucket, l.now())
	if bucket.packets < 1 || bucket.bytes < float64(size) {
		return ErrRateLimited
	}
	bucket.packets--
	bucket.bytes -= float64(size)
	return nil
}

func (l *PairLimiter) refillLocked(bucket *pairBucket, now time.Time) {
	elapsed := now.Sub(bucket.lastRefill).Seconds()
	if elapsed <= 0 {
		return
	}
	bucket.lastRefill = now
	bucket.packets = min(bucket.packets+elapsed*l.packetsPerSecond, l.packetsPerSecond)
	bucket.bytes = min(bucket.bytes+elapsed*l.bytesPerSecond, l.bytesPerSecond)
}

func (l *PairLimiter) pruneLocked(now time.Time) {
	for pairID, bucket := range l.pairs {
		if now.Sub(bucket.lastRefill) > l.idleTimeout {
			delete(l.pairs, pairID)
		}
	}
}

package middleware

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type rateLimitEntry struct {
	count       int
	windowStart time.Time
}

type BoundedRateLimiter struct {
	mu         sync.Mutex
	entries    map[string]rateLimitEntry
	maxEntries int
	now        func() time.Time
}

func NewBoundedRateLimiter(maxEntries int) *BoundedRateLimiter {
	if maxEntries <= 0 {
		maxEntries = 10_000
	}
	return &BoundedRateLimiter{entries: make(map[string]rateLimitEntry), maxEntries: maxEntries, now: time.Now}
}

func (l *BoundedRateLimiter) Middleware(class string, limit int, window time.Duration, identifier func(*gin.Context) string, onDeny ...func(*gin.Context)) gin.HandlerFunc {
	return l.MiddlewareByKey(class, limit, window, func(c *gin.Context) string {
		id := ""
		if identifier != nil {
			id = strings.TrimSpace(identifier(c))
		}
		return c.ClientIP() + "|" + id
	}, onDeny...)
}

func (l *BoundedRateLimiter) MiddlewareByKey(class string, limit int, window time.Duration, keyFn func(*gin.Context) string, onDeny ...func(*gin.Context)) gin.HandlerFunc {
	return func(c *gin.Context) {
		bucket := ""
		if keyFn != nil {
			bucket = strings.TrimSpace(keyFn(c))
		}
		if bucket == "" {
			bucket = c.ClientIP()
		}
		key := strings.TrimSpace(class) + "|" + bucket
		allowed, retryAfter := l.Allow(key, limit, window)
		if !allowed {
			if len(onDeny) > 0 && onDeny[0] != nil {
				onDeny[0](c)
			}
			c.Header("Retry-After", strconv.Itoa(retryAfter))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error":   "rate_limited",
				"message": "too many requests",
			})
			return
		}
		c.Next()
	}
}

func (l *BoundedRateLimiter) Allow(key string, limit int, window time.Duration) (bool, int) {
	return l.allow(strings.TrimSpace(key), limit, window)
}

func (l *BoundedRateLimiter) allow(key string, limit int, window time.Duration) (bool, int) {
	if limit <= 0 || window <= 0 {
		return true, 0
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, exists := l.entries[key]
	if !exists || now.Sub(entry.windowStart) >= window {
		l.makeRoom(now, window)
		l.entries[key] = rateLimitEntry{count: 1, windowStart: now}
		return true, 0
	}
	if entry.count >= limit {
		remaining := entry.windowStart.Add(window).Sub(now)
		retryAfter := int((remaining + time.Second - 1) / time.Second)
		if retryAfter < 1 {
			retryAfter = 1
		}
		return false, retryAfter
	}
	entry.count++
	l.entries[key] = entry
	return true, 0
}

func (l *BoundedRateLimiter) makeRoom(now time.Time, window time.Duration) {
	if len(l.entries) < l.maxEntries {
		return
	}
	for key, entry := range l.entries {
		if now.Sub(entry.windowStart) >= window {
			delete(l.entries, key)
		}
	}
	if len(l.entries) < l.maxEntries {
		return
	}
	// ponytail: O(n) eviction is bounded at 10k keys; use an ordered cache if churn becomes measurable.
	var oldestKey string
	var oldest time.Time
	for key, entry := range l.entries {
		if oldestKey == "" || entry.windowStart.Before(oldest) {
			oldestKey, oldest = key, entry.windowStart
		}
	}
	delete(l.entries, oldestKey)
}

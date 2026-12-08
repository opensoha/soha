package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"
)

const (
	maxOutpostDecisionCacheEntries = 4096
	maxOutpostDecisionCacheTTL     = 10 * time.Second
)

type cachedOutpostDecision struct {
	result    ForwardAuthResult
	expiresAt time.Time
}

type outpostInFlightCall struct {
	done   chan struct{}
	result ForwardAuthResult
	err    error
}

type outpostDecisionCache struct {
	mu       sync.Mutex
	ttl      time.Duration
	entries  map[string]cachedOutpostDecision
	inFlight map[string]*outpostInFlightCall
}

func newOutpostDecisionCache(ttl time.Duration) *outpostDecisionCache {
	if ttl < 0 {
		ttl = 0
	}
	if ttl > maxOutpostDecisionCacheTTL {
		ttl = maxOutpostDecisionCacheTTL
	}
	return &outpostDecisionCache{
		ttl:      ttl,
		entries:  make(map[string]cachedOutpostDecision),
		inFlight: make(map[string]*outpostInFlightCall),
	}
}

func (c *outpostDecisionCache) enabled() bool {
	return c != nil && c.ttl > 0
}

func (c *outpostDecisionCache) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	clear(c.entries)
	c.mu.Unlock()
}

func (c *outpostDecisionCache) get(key string, now time.Time) (ForwardAuthResult, bool) {
	if !c.enabled() {
		return ForwardAuthResult{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return ForwardAuthResult{}, false
	}
	if !now.Before(entry.expiresAt) {
		delete(c.entries, key)
		return ForwardAuthResult{}, false
	}
	return cloneForwardAuthResult(entry.result), true
}

func (c *outpostDecisionCache) set(key string, result ForwardAuthResult, now time.Time) {
	if !c.enabled() || result.Decision != "allow" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= maxOutpostDecisionCacheEntries {
		for k, v := range c.entries {
			if !now.Before(v.expiresAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= maxOutpostDecisionCacheEntries {
			clear(c.entries)
		}
	}
	c.entries[key] = cachedOutpostDecision{
		result:    cloneForwardAuthResult(result),
		expiresAt: now.Add(c.ttl),
	}
}

func (c *outpostDecisionCache) do(ctx context.Context, key string, fn func(context.Context) (ForwardAuthResult, error)) (ForwardAuthResult, error) {
	if c == nil {
		return fn(ctx)
	}
	if err := ctx.Err(); err != nil {
		return ForwardAuthResult{}, err
	}
	c.mu.Lock()
	call, exists := c.inFlight[key]
	if !exists {
		call = &outpostInFlightCall{done: make(chan struct{})}
		c.inFlight[key] = call
	}
	c.mu.Unlock()

	if !exists {
		go c.runCheck(ctx, key, call, fn)
	}
	select {
	case <-ctx.Done():
		return ForwardAuthResult{}, ctx.Err()
	case <-call.done:
		return cloneForwardAuthResult(call.result), call.err
	}
}

func (c *outpostDecisionCache) runCheck(ctx context.Context, key string, call *outpostInFlightCall, fn func(context.Context) (ForwardAuthResult, error)) {
	defer func() {
		if recover() != nil {
			call.err = errOutpostUnavailable
		}
		c.mu.Lock()
		delete(c.inFlight, key)
		close(call.done)
		c.mu.Unlock()
	}()
	upstreamCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), outpostCheckTimeout)
	defer cancel()
	call.result, call.err = fn(upstreamCtx)
}

func cloneForwardAuthResult(res ForwardAuthResult) ForwardAuthResult {
	if res.Headers != nil {
		res.Headers = maps.Clone(res.Headers)
	}
	return res
}

func outpostDecisionCacheKey(configVersion int64, providerID, host, canonicalPath, method, sessionToken, sourceIP string) string {
	tokHash := sha256.Sum256([]byte(sessionToken))
	return fmt.Sprintf("%d|%s|%s|%s|%s|%s|%s",
		configVersion,
		providerID,
		strings.ToLower(strings.TrimSpace(host)),
		canonicalPath,
		strings.ToUpper(strings.TrimSpace(method)),
		hex.EncodeToString(tokHash[:16]),
		strings.TrimSpace(sourceIP),
	)
}

func outpostHostCookieNames(providerID string) (string, string) {
	sum := sha256.Sum256([]byte(strings.TrimSpace(providerID)))
	suffix := hex.EncodeToString(sum[:4])
	return "__Host-soha_proxy_" + suffix, "soha_proxy_" + suffix
}

func resolveOutpostSessionToken(request ForwardAuthRequest, providerID string) string {
	if len(request.Cookies) > 0 && strings.TrimSpace(providerID) != "" {
		hostCookie, plainCookie := outpostHostCookieNames(providerID)
		if tok := strings.TrimSpace(request.Cookies[hostCookie]); tok != "" {
			return tok
		}
		if tok := strings.TrimSpace(request.Cookies[plainCookie]); tok != "" {
			return tok
		}
	}
	if tok := strings.TrimSpace(request.SessionToken); tok != "" {
		return tok
	}
	if len(request.Cookies) > 0 {
		if tok := strings.TrimSpace(request.Cookies["soha_proxy_session"]); tok != "" {
			return tok
		}
	}
	return ""
}

package appgateway

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

const (
	defaultEdgeRateLimitPerMin = 300
	defaultEdgeRateLimitWindow = time.Minute
	maxEdgeRateLimitEntries    = 20_000
	negativeHostCacheTTL       = 3 * time.Second
	maxNegativeHostEntries     = 4_096
)

type edgeRateEntry struct {
	windowStart time.Time
	count       int
}

type edgeRateLimiter struct {
	mu         sync.Mutex
	limit      int
	window     time.Duration
	maxEntries int
	now        func() time.Time
	entries    map[string]edgeRateEntry
}

func newEdgeRateLimiter(limit int, window time.Duration, maxEntries int, now func() time.Time) *edgeRateLimiter {
	if now == nil {
		now = time.Now
	}
	if window <= 0 {
		window = defaultEdgeRateLimitWindow
	}
	if maxEntries < 1 {
		maxEntries = maxEdgeRateLimitEntries
	}
	return &edgeRateLimiter{
		limit:      limit,
		window:     window,
		maxEntries: maxEntries,
		now:        now,
		entries:    make(map[string]edgeRateEntry),
	}
}

func (l *edgeRateLimiter) allow(clientIP, host string) (bool, int) {
	if l == nil || l.limit <= 0 {
		return true, 0
	}
	key := strings.TrimSpace(clientIP) + "|" + strings.ToLower(strings.TrimSpace(host))
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.entries[key]
	if !ok || now.Sub(entry.windowStart) >= l.window {
		if !ok && len(l.entries) >= l.maxEntries {
			l.evictLocked(now)
		}
		l.entries[key] = edgeRateEntry{windowStart: now, count: 1}
		return true, 0
	}
	if entry.count >= l.limit {
		remaining := entry.windowStart.Add(l.window).Sub(now)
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

func (l *edgeRateLimiter) evictLocked(now time.Time) {
	var oldestKey string
	var oldestTime time.Time
	var hasOldest bool
	for k, v := range l.entries {
		if now.Sub(v.windowStart) >= l.window {
			delete(l.entries, k)
			continue
		}
		if !hasOldest || v.windowStart.Before(oldestTime) {
			oldestKey = k
			oldestTime = v.windowStart
			hasOldest = true
		}
	}
	if len(l.entries) >= l.maxEntries && hasOldest {
		delete(l.entries, oldestKey)
	}
}

// resolveClientIP extracts the effective client IP, honoring X-Forwarded-For only
// when the direct peer belongs to trustedProxies.
func resolveClientIP(r *http.Request, trustedProxies []netip.Prefix) string {
	if r == nil {
		return ""
	}
	remoteIP := parseRemoteIP(r.RemoteAddr)
	if !isTrustedPeer(r.RemoteAddr, trustedProxies) {
		return remoteIP
	}
	xffValues := r.Header.Values("X-Forwarded-For")
	if len(xffValues) == 0 {
		return remoteIP
	}
	hops := make([]string, 0, 4)
	for _, raw := range xffValues {
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				hops = append(hops, trimmed)
			}
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		addr, err := netip.ParseAddr(hops[i])
		if err != nil {
			continue
		}
		addr = addr.Unmap()
		if !ipMatchesPrefixes(addr, trustedProxies) {
			return addr.String()
		}
	}
	return remoteIP
}

func parseRemoteIP(remoteAddr string) string {
	trimmed := strings.TrimSpace(remoteAddr)
	if trimmed == "" {
		return "unknown"
	}
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		trimmed = host
	}
	if addr, err := netip.ParseAddr(trimmed); err == nil {
		return addr.Unmap().String()
	}
	return trimmed
}

func ipMatchesPrefixes(addr netip.Addr, prefixes []netip.Prefix) bool {
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

type negativeHostCache struct {
	mu         sync.Mutex
	ttl        time.Duration
	maxEntries int
	now        func() time.Time
	entries    map[string]time.Time
}

func newNegativeHostCache(ttl time.Duration, maxEntries int, now func() time.Time) *negativeHostCache {
	if now == nil {
		now = time.Now
	}
	if ttl <= 0 {
		ttl = negativeHostCacheTTL
	}
	if maxEntries < 1 {
		maxEntries = maxNegativeHostEntries
	}
	return &negativeHostCache{
		ttl:        ttl,
		maxEntries: maxEntries,
		now:        now,
		entries:    make(map[string]time.Time),
	}
}

func (c *negativeHostCache) contains(host string) bool {
	if c == nil || host == "" {
		return false
	}
	key := strings.ToLower(strings.TrimSpace(host))
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	exp, ok := c.entries[key]
	if !ok {
		return false
	}
	if !now.Before(exp) {
		delete(c.entries, key)
		return false
	}
	return true
}

func (c *negativeHostCache) markNotFound(host string) {
	if c == nil || host == "" {
		return
	}
	key := strings.ToLower(strings.TrimSpace(host))
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; !exists && len(c.entries) >= c.maxEntries {
		c.evictLocked(now)
	}
	c.entries[key] = now.Add(c.ttl)
}

func (c *negativeHostCache) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
}

func (c *negativeHostCache) evictLocked(now time.Time) {
	var earliestKey string
	var earliestTime time.Time
	var hasEarliest bool
	for k, exp := range c.entries {
		if !now.Before(exp) {
			delete(c.entries, k)
			continue
		}
		if !hasEarliest || exp.Before(earliestTime) {
			earliestKey = k
			earliestTime = exp
			hasEarliest = true
		}
	}
	if len(c.entries) >= c.maxEntries && hasEarliest {
		delete(c.entries, earliestKey)
	}
}

type dynamicWatchKey struct {
	Host      string
	SessionID string
	UserID    string
}

type dynamicWatchSubscriber struct {
	id      uint64
	initial sohaapi.HostedAppGatewayAccessDecision
	cancel  context.CancelFunc
}

type dynamicWatchGroup struct {
	key     dynamicWatchKey
	host    validatedHost
	session *sessionClaims
	stopCh  chan struct{}
	subs    map[uint64]dynamicWatchSubscriber
}

// dynamicWatcherHub coalesces periodic dynamic-app access rechecks across all
// concurrent WebSocket/SSE/streaming requests sharing the same (host, session).
type dynamicWatcherHub struct {
	mu       sync.Mutex
	nextID   uint64
	interval time.Duration
	evaluate func(ctx context.Context, host validatedHost, session *sessionClaims) (sohaapi.HostedAppGatewayAccessDecision, error)
	groups   map[dynamicWatchKey]*dynamicWatchGroup
}

func newDynamicWatcherHub(
	interval time.Duration,
	evaluate func(ctx context.Context, host validatedHost, session *sessionClaims) (sohaapi.HostedAppGatewayAccessDecision, error),
) *dynamicWatcherHub {
	if interval <= 0 {
		interval = dynamicRecheckInterval
	}
	return &dynamicWatcherHub{
		interval: interval,
		evaluate: evaluate,
		groups:   make(map[dynamicWatchKey]*dynamicWatchGroup),
	}
}

func (h *dynamicWatcherHub) subscribe(
	host validatedHost,
	session *sessionClaims,
	initial sohaapi.HostedAppGatewayAccessDecision,
	cancel context.CancelFunc,
) func() {
	if h == nil || h.evaluate == nil || cancel == nil {
		return func() {}
	}
	key := dynamicWatchKey{Host: host.Hostname}
	var sessionCopy *sessionClaims
	if session != nil {
		key.SessionID = session.SessionID
		key.UserID = session.UserID
		copied := *session
		sessionCopy = &copied
	}

	h.mu.Lock()
	h.nextID++
	subID := h.nextID
	group, exists := h.groups[key]
	if !exists {
		group = &dynamicWatchGroup{
			key:     key,
			host:    host,
			session: sessionCopy,
			stopCh:  make(chan struct{}),
			subs:    make(map[uint64]dynamicWatchSubscriber),
		}
		h.groups[key] = group
		go h.runGroup(group)
	}
	group.subs[subID] = dynamicWatchSubscriber{
		id:      subID,
		initial: cloneDecision(initial),
		cancel:  cancel,
	}
	h.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			h.unsubscribe(key, group, subID)
		})
	}
}

func (h *dynamicWatcherHub) unsubscribe(key dynamicWatchKey, group *dynamicWatchGroup, subID uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	current, ok := h.groups[key]
	if !ok || current != group {
		return
	}
	delete(group.subs, subID)
	if len(group.subs) == 0 {
		delete(h.groups, key)
		close(group.stopCh)
	}
}

func (h *dynamicWatcherHub) runGroup(group *dynamicWatchGroup) {
	ticker := time.NewTicker(h.interval)
	defer ticker.Stop()
	for {
		select {
		case <-group.stopCh:
			return
		case <-ticker.C:
		}
		checkCtx, checkCancel := context.WithTimeout(context.Background(), dynamicRecheckTimeout)
		decision, err := h.evaluate(checkCtx, group.host, group.session)
		checkCancel()
		h.applyPollResult(group, decision, err)
	}
}

func (h *dynamicWatcherHub) applyPollResult(group *dynamicWatchGroup, decision sohaapi.HostedAppGatewayAccessDecision, err error) {
	var toCancel []context.CancelFunc
	h.mu.Lock()
	current, ok := h.groups[group.key]
	if ok && current == group {
		for id, sub := range group.subs {
			if err != nil || !dynamicDecisionMatches(sub.initial, decision) {
				toCancel = append(toCancel, sub.cancel)
				delete(group.subs, id)
			}
		}
		if len(group.subs) == 0 {
			delete(h.groups, group.key)
			close(group.stopCh)
		}
	}
	h.mu.Unlock()

	for _, cancel := range toCancel {
		cancel()
	}
}

func dynamicDecisionMatches(initial, current sohaapi.HostedAppGatewayAccessDecision) bool {
	if current.Decision != sohaapi.HostedAppAccessDecisionKindAllow ||
		current.AppStatus != initial.AppStatus ||
		current.RuntimeService != initial.RuntimeService ||
		current.ActiveRevisionID != initial.ActiveRevisionID ||
		current.User == nil || initial.User == nil ||
		current.User.ID != initial.User.ID ||
		current.User.DisplayName != initial.User.DisplayName {
		return false
	}
	if forwardedVisitorHeaderValue(current.User.Email, visitorEmailHeaderCap) != forwardedVisitorHeaderValue(initial.User.Email, visitorEmailHeaderCap) {
		return false
	}
	return forwardedVisitorHeaderValue(current.User.Department, visitorDeptHeaderCap) == forwardedVisitorHeaderValue(initial.User.Department, visitorDeptHeaderCap)
}

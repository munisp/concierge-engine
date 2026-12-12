// Package httpx: rate-limiting primitives (stdlib-only token bucket).
//
// The limiter is in-process; multi-replica deployments need a shared backend
// (Redis / CDN) for fleet-wide ceilings. This layer still protects each
// replica from being individually overwhelmed.
package httpx

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

// RouteClass groups endpoints by cost/sensitivity for differentiated limits.
type RouteClass string

const (
	RouteRead    RouteClass = "read"    // GET, HEAD — cheap
	RouteWrite   RouteClass = "write"   // POST, PUT, PATCH, DELETE — mutating
	RouteWebhook RouteClass = "webhook" // inbound webhooks — bursty, signed
)

// RateConfig is the per-class token-bucket parameters.
type RateConfig struct {
	RPS   float64 // tokens added per second
	Burst int     // bucket capacity
}

// Limiter is a per-tenant + per-key token-bucket rate limiter.
// A "key" is typically an API-key hash or a client IP; the tenant bucket
// protects the tenant's overall quota, the key bucket protects against
// one noisy neighbour exhausting the tenant budget.
type Limiter struct {
	mu      sync.RWMutex
	buckets map[bucketKey]*bucket
	clock   func() time.Time
	// configs maps route class -> default rate config.
	configs map[RouteClass]RateConfig
	// staleAfter is how long an untouched bucket lives before sweep.
	staleAfter time.Duration
	lastSweep  time.Time
}

type bucketKey struct {
	scope string // "tenant:<id>" or "key:<hash>"
	class RouteClass
}

type bucket struct {
	tokens float64
	last   time.Time
	config RateConfig
}

// NewLimiter builds a limiter with the given defaults. Pass nil configs
// to use the built-in defaults (read 100/200, write 20/40, webhook 50/100).
func NewLimiter(configs map[RouteClass]RateConfig, clock func() time.Time) *Limiter {
	if configs == nil {
		configs = map[RouteClass]RateConfig{
			RouteRead:    {RPS: 100, Burst: 200},
			RouteWrite:   {RPS: 20, Burst: 40},
			RouteWebhook: {RPS: 50, Burst: 100},
		}
	}
	if clock == nil {
		clock = time.Now
	}
	return &Limiter{
		buckets:    map[bucketKey]*bucket{},
		clock:      clock,
		configs:    configs,
		staleAfter: 10 * time.Minute,
		lastSweep:  clock(),
	}
}

// Allow checks whether one request is permitted for (scope, class).
// It returns (permitted, retryAfter). retryAfter is zero when permitted.
func (l *Limiter) Allow(scope string, class RouteClass) (bool, time.Duration) {
	key := bucketKey{scope: scope, class: class}
	now := l.clock()

	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[key]
	if !ok {
		cfg, ok := l.configs[class]
		if !ok {
			cfg = RateConfig{RPS: 10, Burst: 20} // honest degrade
		}
		b = &bucket{tokens: float64(cfg.Burst), last: now, config: cfg}
		l.buckets[key] = b
	}

	// Replenish tokens based on elapsed time.
	elapsed := now.Sub(b.last).Seconds()
	b.tokens += elapsed * b.config.RPS
	if b.tokens > float64(b.config.Burst) {
		b.tokens = float64(b.config.Burst)
	}
	b.last = now

	if b.tokens >= 1 {
		b.tokens--
		l.sweepIfNeeded(now)
		return true, 0
	}

	// Calculate honest Retry-After for the next token.
	retryAfter := time.Duration((1-b.tokens)/b.config.RPS*float64(time.Second)) + time.Millisecond
	if retryAfter < time.Millisecond {
		retryAfter = time.Millisecond
	}
	l.sweepIfNeeded(now)
	return false, retryAfter
}

func (l *Limiter) sweepIfNeeded(now time.Time) {
	if len(l.buckets) > 1024 && now.Sub(l.lastSweep) > time.Minute {
		for k, v := range l.buckets {
			if now.Sub(v.last) > l.staleAfter {
				delete(l.buckets, k)
			}
		}
		l.lastSweep = now
	}
}

// SetConfig overrides the rate config for a class at runtime (e.g. tests).
func (l *Limiter) SetConfig(class RouteClass, cfg RateConfig) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.configs[class] = cfg
}

// Middleware returns an http.Handler that rate-limits before calling next.
// ScopeFn extracts the scope string from the request (e.g. tenant ID or IP).
// ClassFn maps the request to a route class.
func (l *Limiter) Middleware(next http.Handler, scopeFn func(*http.Request) string, classFn func(*http.Request) RouteClass) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope := scopeFn(r)
		class := classFn(r)
		if scope == "" {
			scope = "anonymous"
		}
		ok, retry := l.Allow(scope, class)
		if !ok {
			w.Header().Set("Retry-After", fmt.Sprintf("%.0f", retry.Seconds()))
			var env ErrorEnvelope
			env.Error.Code = "rate_limited"
			env.Error.Message = "too many requests — back off and retry"
			WriteJSON(w, http.StatusTooManyRequests, env)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// StandardScope extracts a scope from X-Tenant-ID, falling back to a
// truncated hash of the Authorization header, then client IP.
func StandardScope(r *http.Request) string {
	if tid := r.Header.Get("X-Tenant-ID"); tid != "" {
		return "tenant:" + tid
	}
	if auth := r.Header.Get("Authorization"); auth != "" {
		return "key:" + auth[:min(len(auth), 16)]
	}
	host, _, _ := splitHostPort(r.RemoteAddr)
	if host != "" {
		return "ip:" + host
	}
	return "ip:unknown"
}

// StandardClass maps HTTP method to route class.
func StandardClass(r *http.Request) RouteClass {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		return RouteRead
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		if isWebhookPath(r.URL.Path) {
			return RouteWebhook
		}
		return RouteWrite
	}
	return RouteWrite
}

func isWebhookPath(p string) bool {
	return containsString(p, "/webhook") || containsString(p, "/webhooks/")
}

func containsString(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > len(substr) && containsAt(s, substr))
}

func containsAt(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func splitHostPort(addr string) (host, port string, err error) {
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			return addr[:i], addr[i+1:], nil
		}
		if addr[i] == ']' {
			break
		}
	}
	return addr, "", nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

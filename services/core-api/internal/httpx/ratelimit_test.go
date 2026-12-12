package httpx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLimiterTokenBucketMath(t *testing.T) {
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	l := NewLimiter(map[RouteClass]RateConfig{
		RouteRead: {RPS: 2, Burst: 3},
	}, clock)

	// Burst of 3 passes immediately.
	for i := 0; i < 3; i++ {
		ok, _ := l.Allow("t1", RouteRead)
		if !ok {
			t.Fatalf("request %d should pass (burst)", i)
		}
	}

	// 4th request is denied.
	ok, retry := l.Allow("t1", RouteRead)
	if ok {
		t.Fatal("4th request should be denied")
	}
	if retry <= 0 {
		t.Fatal("retry-after must be positive when denied")
	}

	// After 0.5s we have 1 new token (2 rps * 0.5s = 1).
	now = now.Add(500 * time.Millisecond)
	ok, _ = l.Allow("t1", RouteRead)
	if !ok {
		t.Fatal("should have 1 token after 0.5s")
	}

	// Still denied (0 tokens).
	ok, _ = l.Allow("t1", RouteRead)
	if ok {
		t.Fatal("should still be denied")
	}
}

func TestLimiterPerTenantIsolation(t *testing.T) {
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	l := NewLimiter(map[RouteClass]RateConfig{
		RouteRead: {RPS: 1, Burst: 1},
	}, clock)

	// Tenant A exhausts its bucket.
	l.Allow("tenant:A", RouteRead)
	ok, _ := l.Allow("tenant:A", RouteRead)
	if ok {
		t.Fatal("tenant A should be rate-limited")
	}

	// Tenant B is unaffected.
	ok, _ = l.Allow("tenant:B", RouteRead)
	if !ok {
		t.Fatal("tenant B should be allowed")
	}

	// Per-key isolation within tenant.
	l2 := NewLimiter(map[RouteClass]RateConfig{
		RouteRead: {RPS: 1, Burst: 1},
	}, clock)
	l2.Allow("key:k1", RouteRead)
	ok, _ = l2.Allow("key:k1", RouteRead)
	if ok {
		t.Fatal("key k1 should be rate-limited")
	}
	ok, _ = l2.Allow("key:k2", RouteRead)
	if !ok {
		t.Fatal("key k2 should be allowed independently")
	}
}

func TestLimiter429Shape(t *testing.T) {
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	l := NewLimiter(map[RouteClass]RateConfig{
		RouteWrite: {RPS: 1, Burst: 2},
	}, clock)

	handler := l.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), func(r *http.Request) string { return "t1" }, func(r *http.Request) RouteClass { return RouteWrite })

	// First two requests pass (burst 2).
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("first request: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("second request: %d", rec.Code)
	}

	// Third request is 429 with Retry-After.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", rec.Code)
	}
	ra := rec.Header().Get("Retry-After")
	if ra == "" {
		t.Fatal("429 missing Retry-After")
	}
	var env ErrorEnvelope
	if err := json.NewDecoder(rec.Body).Decode(&env); err != nil {
		t.Fatal(err)
	}
	if env.Error.Code != "rate_limited" {
		t.Fatalf("expected code rate_limited, got %q", env.Error.Code)
	}
}

func TestLimiterStaleCleanup(t *testing.T) {
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	l := NewLimiter(map[RouteClass]RateConfig{
		RouteRead: {RPS: 1, Burst: 1},
	}, clock)

	// Create many buckets.
	for i := 0; i < 1100; i++ {
		l.Allow(fmt.Sprintf("tenant:%d", i), RouteRead)
	}
	if len(l.buckets) < 1000 {
		t.Fatalf("expected many buckets, got %d", len(l.buckets))
	}

	// Advance past stale threshold.
	now = now.Add(11 * time.Minute)
	// Trigger sweep by allowing one more.
	l.Allow("tenant:trigger", RouteRead)

	if len(l.buckets) > 100 {
		t.Fatalf("expected stale buckets cleaned, got %d", len(l.buckets))
	}
}

func TestLimiterWebhookClass(t *testing.T) {
	_ = NewLimiter(nil, nil)
	if StandardClass(httptest.NewRequest(http.MethodPost, "/v1/payments/stripe/webhook", nil)) != RouteWebhook {
		t.Fatal("stripe webhook should be RouteWebhook")
	}
	if StandardClass(httptest.NewRequest(http.MethodPost, "/v1/payments/paystack/webhook", nil)) != RouteWebhook {
		t.Fatal("paystack webhook should be RouteWebhook")
	}
	if StandardClass(httptest.NewRequest(http.MethodGet, "/v1/catalog", nil)) != RouteRead {
		t.Fatal("GET catalog should be RouteRead")
	}
	if StandardClass(httptest.NewRequest(http.MethodPost, "/v1/requests", nil)) != RouteWrite {
		t.Fatal("POST requests should be RouteWrite")
	}
}

func TestLimiterStandardScope(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Tenant-ID", "t1")
	if s := StandardScope(req); s != "tenant:t1" {
		t.Fatalf("expected tenant:t1, got %q", s)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set("Authorization", "Bearer abcdef123456")
	if s := StandardScope(req2); s != "key:Bearer abcdef123" {
		t.Fatalf("expected key prefix, got %q", s)
	}
}

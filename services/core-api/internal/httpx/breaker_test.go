package httpx

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBreakerClosedToOpen(t *testing.T) {
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	b := NewBreaker("test", 3, WithBreakerClock(clock), WithBreakerCooldown(5*time.Second))

	// 3 failures should open the breaker.
	for i := 0; i < 3; i++ {
		err := b.Call(func() error { return fmt.Errorf("boom") })
		if err == nil {
			t.Fatal("expected error")
		}
	}

	if b.State() != StateOpen {
		t.Fatalf("expected open, got %v", b.State())
	}

	// Next call fails fast with BreakerOpen.
	err := b.Call(func() error { return nil })
	if !errors.Is(err, BreakerOpen) {
		t.Fatalf("expected BreakerOpen, got %v", err)
	}
}

func TestBreakerHalfOpenProbe(t *testing.T) {
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	b := NewBreaker("test", 2, WithBreakerClock(clock), WithBreakerCooldown(10*time.Second))

	// Open the breaker.
	b.Call(func() error { return fmt.Errorf("boom") })
	b.Call(func() error { return fmt.Errorf("boom") })
	if b.State() != StateOpen {
		t.Fatal("expected open")
	}

	// Not enough time passed — still open.
	now = now.Add(5 * time.Second)
	err := b.Call(func() error { return nil })
	if !errors.Is(err, BreakerOpen) {
		t.Fatal("expected still open")
	}

	// Cooldown elapsed — half-open, probe passes.
	now = now.Add(6 * time.Second)
	err = b.Call(func() error { return nil })
	if err != nil {
		t.Fatalf("probe should pass: %v", err)
	}
	if b.State() != StateClosed {
		t.Fatalf("expected closed after successful probe, got %v", b.State())
	}
}

func TestBreakerHalfOpenProbeFails(t *testing.T) {
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	b := NewBreaker("test", 2, WithBreakerClock(clock), WithBreakerCooldown(10*time.Second))

	b.Call(func() error { return fmt.Errorf("boom") })
	b.Call(func() error { return fmt.Errorf("boom") })

	now = now.Add(11 * time.Second)
	err := b.Call(func() error { return fmt.Errorf("probe fail") })
	if err == nil {
		t.Fatal("expected probe failure")
	}
	if b.State() != StateOpen {
		t.Fatalf("expected open after failed probe, got %v", b.State())
	}
}

func TestBreakerMetrics(t *testing.T) {
	b := NewBreaker("metrics-test", 5)
	b.Call(func() error { return nil })
	b.Call(func() error { return nil })
	b.Call(func() error { return fmt.Errorf("fail") })

	// Force open and get a rejection.
	for i := 0; i < 5; i++ {
		b.Call(func() error { return fmt.Errorf("boom") })
	}
	b.Call(func() error { return nil }) // rejected

	m := b.Metrics()
	if m.Name != "metrics-test" {
		t.Fatalf("name: %s", m.Name)
	}
	if m.State != "open" {
		t.Fatalf("expected open state, got %s", m.State)
	}
	if m.Total != 9 {
		t.Fatalf("expected 9 total, got %d", m.Total)
	}
	if m.Success != 2 {
		t.Fatalf("expected 2 success, got %d", m.Success)
	}
	if m.Failed != 5 {
		t.Fatalf("expected 5 failed, got %d", m.Failed)
	}
	if m.Rejected != 2 {
		t.Fatalf("expected 2 rejected, got %d", m.Rejected)
	}
}

func TestBreakerRoundTripper(t *testing.T) {
	var requests int
	base := http.RoundTripper(http.DefaultTransport)
	// Use a test server to avoid real network.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	b := NewBreaker("rt-test", 2, WithBreakerCooldown(1*time.Second))
	brt := &BreakerRoundTripper{Base: base, Breaker: b}

	req, _ := http.NewRequest(http.MethodGet, ts.URL, nil)
	_, err := brt.RoundTrip(req)
	if err == nil {
		t.Fatal("expected error on 503")
	}
	_, err = brt.RoundTrip(req)
	if err == nil {
		t.Fatal("expected error on 503")
	}

	// Breaker should be open now.
	if b.State() != StateOpen {
		t.Fatalf("expected open, got %v", b.State())
	}

	_, err = brt.RoundTrip(req)
	if !errors.Is(err, BreakerOpen) {
		t.Fatalf("expected BreakerOpen, got %v", err)
	}
}

func TestBreakerReset(t *testing.T) {
	b := NewBreaker("reset", 1)
	b.Call(func() error { return fmt.Errorf("boom") })
	if b.State() != StateOpen {
		t.Fatal("expected open")
	}
	b.Reset()
	if b.State() != StateClosed {
		t.Fatal("expected closed after reset")
	}
	err := b.Call(func() error { return nil })
	if err != nil {
		t.Fatal("expected success after reset")
	}
}

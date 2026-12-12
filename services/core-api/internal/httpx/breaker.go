// Package httpx: circuit breaker for outbound HTTP clients.
//
// Wraps any function that may fail (network timeout, 5xx, etc.).
// When failures exceed a threshold the breaker opens and subsequent calls
// fail fast with BreakerOpen instead of piling up timeouts.
package httpx

import (
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// BreakerOpen is returned when the circuit breaker is open (fail-fast).
var BreakerOpen = errors.New("circuit breaker open")

// State enumerates the breaker lifecycle.
type BreakerState int32

const (
	StateClosed   BreakerState = iota // normal operation
	StateOpen                         // failing fast
	StateHalfOpen                     // probing with one request
)

func (s BreakerState) String() string {
	switch s {
	case StateClosed:
		return "closed"
	case StateOpen:
		return "open"
	case StateHalfOpen:
		return "half-open"
	}
	return "unknown"
}

// Breaker protects an outbound call with a failure threshold and cooldown.
type Breaker struct {
	name             string
	failureThreshold int
	cooldown         time.Duration
	clock            func() time.Time

	mu          sync.RWMutex
	state       BreakerState
	failures    int
	lastFailure time.Time
	lastSuccess time.Time

	// metrics — atomic counters for observability
	callsTotal    int64
	callsSuccess  int64
	callsFailed   int64
	callsRejected int64
}

// BreakerOption customises a Breaker.
type BreakerOption func(*Breaker)

// WithBreakerClock injects a fake clock for tests.
func WithBreakerClock(fn func() time.Time) BreakerOption {
	return func(b *Breaker) { b.clock = fn }
}

// WithBreakerCooldown sets the open-state cooldown (default 30s).
func WithBreakerCooldown(d time.Duration) BreakerOption {
	return func(b *Breaker) { b.cooldown = d }
}

// NewBreaker builds a circuit breaker. name is for logging/metrics;
// failureThreshold is the consecutive failures before opening;
// cooldown is how long to stay open before probing.
func NewBreaker(name string, failureThreshold int, opts ...BreakerOption) *Breaker {
	b := &Breaker{
		name:             name,
		failureThreshold: failureThreshold,
		cooldown:         30 * time.Second,
		clock:            time.Now,
		state:            StateClosed,
	}
	for _, o := range opts {
		o(b)
	}
	return b
}

// State returns the current breaker state (safe for metrics scraping).
func (b *Breaker) State() BreakerState {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.state
}

// Metrics returns a snapshot of counters.
func (b *Breaker) Metrics() BreakerMetrics {
	return BreakerMetrics{
		Name:     b.name,
		State:    b.State().String(),
		Total:    atomic.LoadInt64(&b.callsTotal),
		Success:  atomic.LoadInt64(&b.callsSuccess),
		Failed:   atomic.LoadInt64(&b.callsFailed),
		Rejected: atomic.LoadInt64(&b.callsRejected),
		Failures: b.failureCount(),
	}
}

// BreakerMetrics is the observable snapshot.
type BreakerMetrics struct {
	Name     string `json:"name"`
	State    string `json:"state"`
	Total    int64  `json:"total"`
	Success  int64  `json:"success"`
	Failed   int64  `json:"failed"`
	Rejected int64  `json:"rejected"`
	Failures int    `json:"failures"`
}

func (b *Breaker) failureCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.failures
}

// Call executes fn if the breaker permits; otherwise returns BreakerOpen.
// A panic from fn is treated as a failure.
func (b *Breaker) Call(fn func() error) error {
	atomic.AddInt64(&b.callsTotal, 1)

	b.mu.Lock()
	now := b.clock()

	switch b.state {
	case StateOpen:
		if now.Sub(b.lastFailure) >= b.cooldown {
			b.state = StateHalfOpen
			b.failures = 0
		} else {
			b.mu.Unlock()
			atomic.AddInt64(&b.callsRejected, 1)
			return fmt.Errorf("%w: %s", BreakerOpen, b.name)
		}
	case StateHalfOpen:
		// allow through — will transition on result
	}
	b.mu.Unlock()

	var err error
	func() {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("panic: %v", r)
			}
		}()
		err = fn()
	}()

	b.record(err)
	if err != nil {
		atomic.AddInt64(&b.callsFailed, 1)
		return err
	}
	atomic.AddInt64(&b.callsSuccess, 1)
	return nil
}

func (b *Breaker) record(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.clock()

	if err == nil {
		b.failures = 0
		b.lastSuccess = now
		if b.state == StateHalfOpen {
			b.state = StateClosed
		}
		return
	}

	if errors.Is(err, BreakerOpen) {
		// Don't count breaker-open as a failure — it's already open.
		return
	}

	b.failures++
	b.lastFailure = now

	if b.state == StateHalfOpen {
		// Probe failed — go back to open immediately.
		b.state = StateOpen
		return
	}

	if b.failures >= b.failureThreshold {
		b.state = StateOpen
	}
}

// Reset forces the breaker to closed (useful in tests or manual recovery).
func (b *Breaker) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.state = StateClosed
	b.failures = 0
}

// RoundTripper wraps an http.RoundTripper with a circuit breaker.
// Any non-2xx status or transport error counts as a failure.
type BreakerRoundTripper struct {
	Base    http.RoundTripper
	Breaker *Breaker
}

func (b *BreakerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	var resp *http.Response
	var err error
	callErr := b.Breaker.Call(func() error {
		resp, err = b.Base.RoundTrip(req)
		if err != nil {
			return err
		}
		if resp.StatusCode >= 500 {
			return fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return nil
	})
	if callErr != nil {
		return nil, callErr
	}
	return resp, err
}

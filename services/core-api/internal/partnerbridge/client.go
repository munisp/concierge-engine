// Package partnerbridge is the concierge-engine side of the
// LiveryOS integration seam: CE is the DEMAND platform, LiveryOS is
// the SUPPLY platform. CE farms chauffeur demand into LiveryOS through
// the partner edge using a scoped partner key (partner.farm_in,
// bookings.create, quotes.request — never a god-mode key).
//
// Honesty rules mirrored from LiveryOS:
//   - Money is integer minor units; the currency must match the
//     configured market (EUR ledger 1 / NGN ledger 2) — currencies are
//     never converted or blended.
//   - Every booking carries an idempotency key; a retry regenerates
//     the SAME key, so a duplicate submit replays instead of
//     double-booking.
//   - The client refuses non-https base URLs and missing keys — a
//     misconfigured partner integration fails closed, not silently
//     open.
package partnerbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
)

// ErrNotConfigured is returned when the bridge is used without the
// wiring it needs. We refuse rather than pretend demand was farmed in.
var ErrNotConfigured = errors.New("partnerbridge: not configured")

// MarketCurrency maps a market to its settlement currency. One ledger
// per currency, matching the LiveryOS funds layer.
var MarketCurrency = map[string]string{
	"PT": "EUR",
	"NG": "NGN",
}

// Service types CE is allowed to farm in (LiveryOS enforces the same
// fence server-side; enforcing it here too catches bugs at the source).
var farmInServiceTypes = map[string]bool{
	"transport":     true,
	"multi_service": true,
}

// HTTPClient is the injectable transport (http.DefaultClient in prod,
// a fake in tests).
type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

// Client farms CE demand into a LiveryOS tenant's partner edge.
type Client struct {
	baseURL    string
	partnerKey string
	market     string
	http       HTTPClient
	timeout    time.Duration
	breaker    *httpx.Breaker
}

// NewClient validates configuration up front — a bridge that is wrong
// at construction must never reach production traffic.
func NewClient(baseURL, partnerKey, market string, hc HTTPClient, opts ...ClientOption) (*Client, error) {
	if !strings.HasPrefix(baseURL, "https://") {
		return nil, fmt.Errorf("%w: base URL must be https, got %q", ErrNotConfigured, baseURL)
	}
	if partnerKey == "" {
		return nil, fmt.Errorf("%w: partner key required", ErrNotConfigured)
	}
	if _, ok := MarketCurrency[market]; !ok {
		return nil, fmt.Errorf("%w: unknown market %q", ErrNotConfigured, market)
	}
	if hc == nil {
		hc = http.DefaultClient
	}
	c := &Client{baseURL: strings.TrimRight(baseURL, "/"),
		partnerKey: partnerKey, market: market,
		http: hc, timeout: 15 * time.Second}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// ClientOption customises the partner bridge client.
type ClientOption func(*Client)

// WithBreaker wires a circuit breaker around outbound calls.
func WithBreaker(b *httpx.Breaker) ClientOption {
	return func(c *Client) {
		c.breaker = b
	}
}

// QuoteRequest asks LiveryOS for a supply-side quote.
type QuoteRequest struct {
	Pickup        string `json:"pickup"`
	Dropoff       string `json:"dropoff"`
	PickupAt      string `json:"pickup_at"` // RFC3339, tz-aware — naive times rejected server-side
	Passengers    int    `json:"passengers"`
	ServiceType   string `json:"service_type"`
	Currency      string `json:"currency"`
	CorrelationID string `json:"correlation_id"` // CE ServiceRequest id
	// Optional (2026-12-16): where the trip starts and ends, when Concierge knows, so LiveryOS can price
	// by distance. Absent = LiveryOS prices without distance.
	PickupLat  *float64 `json:"pickup_lat,omitempty"`
	PickupLng  *float64 `json:"pickup_lng,omitempty"`
	DropoffLat *float64 `json:"dropoff_lat,omitempty"`
	DropoffLng *float64 `json:"dropoff_lng,omitempty"`
}

// Quote is the supply-side answer. Amount is integer minor units.
type Quote struct {
	QuoteID     string `json:"quote_id"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	ExpiresAt   string `json:"expires_at"`
	Engine      string `json:"engine"` // pricing engine provenance
}

// BookingRequest converts a ServiceRequest basket line into a farmed
// booking. IdempotencyKey is REQUIRED and must be stable per
// ServiceRequest (e.g. uuid5 of sr id + item id) so retries are safe.
type BookingRequest struct {
	QuoteID        string `json:"quote_id"`
	CorrelationID  string `json:"correlation_id"`
	IdempotencyKey string `json:"-"` // sent as header, not body
	Notes          string `json:"notes,omitempty"`
}

// Booking is the confirmed farmed-in demand.
type Booking struct {
	BookingID string `json:"booking_id"`
	Status    string `json:"status"`
	Tenant    string `json:"tenant"`
}

func (c *Client) validateQuoteRequest(q *QuoteRequest) error {
	if !farmInServiceTypes[q.ServiceType] {
		return fmt.Errorf("partnerbridge: service type %q not farmable — CE farm-in is transport/multi_service only", q.ServiceType)
	}
	if want := MarketCurrency[c.market]; q.Currency != want {
		return fmt.Errorf("partnerbridge: currency %q fenced — market %s settles in %s", q.Currency, c.market, want)
	}
	if q.Passengers <= 0 {
		return fmt.Errorf("partnerbridge: passengers must be positive")
	}
	if q.CorrelationID == "" {
		return fmt.Errorf("partnerbridge: correlation id required — farmed demand without a ServiceRequest link is untraceable")
	}
	return nil
}

// RequestQuote prices a service request against LiveryOS supply.
func (c *Client) RequestQuote(ctx context.Context, q *QuoteRequest) (*Quote, error) {
	if err := c.validateQuoteRequest(q); err != nil {
		return nil, err
	}
	var out Quote
	if err := c.post(ctx, "/api/partner/quotes", q, "", q.CorrelationID, &out); err != nil {
		return nil, err
	}
	if out.AmountMinor <= 0 {
		return nil, fmt.Errorf("partnerbridge: quote %q returned non-positive amount — refusing to book against it", out.QuoteID)
	}
	if out.Currency != q.Currency {
		return nil, fmt.Errorf("partnerbridge: quote currency drift %q -> %q refused", q.Currency, out.Currency)
	}
	return &out, nil
}

// CreateBooking farms the demand in. The idempotency key makes a CE
// retry (Temporal activity retry, operator double-click) replay the
// stored booking instead of creating a duplicate.
func (c *Client) CreateBooking(ctx context.Context, b *BookingRequest) (*Booking, error) {
	if b.QuoteID == "" {
		return nil, fmt.Errorf("partnerbridge: booking requires a quote — unpriced demand is never farmed")
	}
	if b.IdempotencyKey == "" {
		return nil, fmt.Errorf("partnerbridge: idempotency key required for any booking")
	}
	var out Booking
	if err := c.post(ctx, "/api/partner/bookings", b, b.IdempotencyKey, b.CorrelationID, &out); err != nil {
		return nil, err
	}
	if out.BookingID == "" {
		return nil, fmt.Errorf("partnerbridge: empty booking id in response — treating as failure, not success")
	}
	return &out, nil
}

// corr is the CE-side correlation id (ServiceRequest id): echoed as
// X-Correlation-Id so LiveryOS's request log and CE's log join on one
// value end to end (Phase AL).
func (c *Client) post(ctx context.Context, path string, in any, idemKey, corr string, out any) error {
	fn := func() error {
		body, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("partnerbridge: encode: %w", err)
		}
		ctx, cancel := context.WithTimeout(ctx, c.timeout)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			c.baseURL+path, bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("partnerbridge: build request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Api-Key", c.partnerKey)
		if idemKey != "" {
			req.Header.Set("Idempotency-Key", idemKey)
		}
		if corr != "" {
			req.Header.Set("X-Correlation-Id", corr)
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("partnerbridge: transport: %w", err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return fmt.Errorf("partnerbridge: read response: %w", err)
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return fmt.Errorf("partnerbridge: partner key rejected (%d) — check scopes and tenant LIVE status", resp.StatusCode)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("partnerbridge: %s returned %d: %s", path, resp.StatusCode, truncate(string(data), 300))
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("partnerbridge: decode response: %w", err)
		}
		return nil
	}
	if c.breaker != nil {
		return c.breaker.Call(fn)
	}
	return fn()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

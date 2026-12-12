// Package ml provides a Go client for the ML scoring service.
//
// Design contract: every caller degrades gracefully on ML failure.
// The client never blocks the booking/payment path — ErrMLUnavailable
// is returned when the service is unconfigured or unreachable, and
// callers must fail-open with audit provenance.
package ml

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
)

// ErrMLUnavailable is returned when CE_ML_URL is unset or the service
// cannot be reached. Callers must fail-open and record provenance.
var ErrMLUnavailable = fmt.Errorf("ml scoring service unavailable")

// Client calls the WSGI scoring endpoints at /ml/score/{fraud,demand,gnn}.
type Client struct {
	base    string
	client  *http.Client
	timeout time.Duration
	breaker *httpx.Breaker
}

// Option customises the client (tests inject transports, adjust timeouts).
type Option func(*Client)

// WithTransport overrides the default HTTP transport.
func WithTransport(tr http.RoundTripper) Option {
	return func(c *Client) {
		c.client.Transport = tr
	}
}

// WithTimeout overrides the default 150 ms p99 budget.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) {
		c.timeout = d
		c.client.Timeout = d
	}
}

// WithBreaker wires a circuit breaker around outbound calls.
func WithBreaker(b *httpx.Breaker) Option {
	return func(c *Client) {
		c.breaker = b
	}
}

// NewClient builds a Client from a base URL (empty = unavailable).
func NewClient(baseURL string, opts ...Option) *Client {
	c := &Client{
		base:    baseURL,
		client:  &http.Client{Timeout: 150 * time.Millisecond},
		timeout: 150 * time.Millisecond,
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Available reports whether the client has a non-empty base URL.
func (c *Client) Available() bool { return c.base != "" }

// ------------------------------------------------------------------ request/response types

// FraudRecord is one row sent to /ml/score/fraud.
type FraudRecord struct {
	AmountMinor   int64  `json:"amount_minor"`
	Currency      string `json:"currency"`
	Hour          int    `json:"hour"`
	DayOfWeek     int    `json:"day_of_week"`
	ZoneID        string `json:"zone_id"`
	TripType      string `json:"trip_type"`
	ClientSegment string `json:"client_segment"`
	State         string `json:"state"`
}

// FraudResponse is the scoring result for a single record.
type FraudResponse struct {
	Score          float64 `json:"score"`
	ModelVersion   string  `json:"model_version"`
	DataProvenance string  `json:"data_provenance"`
	Shadow         bool    `json:"shadow"`
	ShadowScore    float64 `json:"shadow_score,omitempty"`
	ShadowVersion  string  `json:"shadow_version,omitempty"`
	MLUnavailable  bool    `json:"-"` // set by caller when ML is down
}

// DemandRecord is one row sent to /ml/score/demand.
type DemandRecord struct {
	ZoneID    string `json:"zone_id"`
	Hour      int    `json:"hour"`
	DayOfWeek int    `json:"day_of_week"`
	Month     int    `json:"month"`
}

// DemandResponse is the scoring result for a single record.
type DemandResponse struct {
	Score          float64 `json:"score"`
	ModelVersion   string  `json:"model_version"`
	DataProvenance string  `json:"data_provenance"`
	Shadow         bool    `json:"shadow"`
	ShadowScore    float64 `json:"shadow_score,omitempty"`
	ShadowVersion  string  `json:"shadow_version,omitempty"`
	MLUnavailable  bool    `json:"-"`
}

// ------------------------------------------------------------------ generic POST helper

func (c *Client) post(ctx context.Context, path string, payload any, out any) error {
	if c.base == "" {
		return ErrMLUnavailable
	}
	fn := func() error {
		body, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.client.Do(req)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrMLUnavailable, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusServiceUnavailable {
			return ErrMLUnavailable
		}
		if resp.StatusCode >= 300 {
			return fmt.Errorf("ml scoring: status %d", resp.StatusCode)
		}
		return json.NewDecoder(resp.Body).Decode(out)
	}
	if c.breaker != nil {
		if err := c.breaker.Call(fn); err != nil {
			return err
		}
		return nil
	}
	return fn()
}

// ------------------------------------------------------------------ fraud scoring

type fraudPayload struct {
	Records  []FraudRecord `json:"records"`
	TenantID string        `json:"tenant_id,omitempty"`
	EntityID string        `json:"entity_id,omitempty"`
	Shadow   bool          `json:"shadow,omitempty"`
}

type fraudAPIResponse struct {
	Predictions    []float64 `json:"predictions"`
	ModelVersion   string    `json:"model_version"`
	DataProvenance string    `json:"data_provenance"`
	Shadow         bool      `json:"shadow"`
	ShadowScores   []float64 `json:"shadow_scores,omitempty"`
	ShadowVersion  string    `json:"shadow_version,omitempty"`
	Error          string    `json:"error,omitempty"`
}

// ScoreFraud calls /ml/score/fraud with a single record.
// Returns ErrMLUnavailable when the service is down or unconfigured.
func (c *Client) ScoreFraud(ctx context.Context, tenantID, entityID string, rec FraudRecord, shadow bool) (*FraudResponse, error) {
	var apiResp fraudAPIResponse
	if err := c.post(ctx, "/ml/score/fraud", fraudPayload{
		Records:  []FraudRecord{rec},
		TenantID: tenantID,
		EntityID: entityID,
		Shadow:   shadow,
	}, &apiResp); err != nil {
		return nil, err
	}
	if len(apiResp.Predictions) == 0 {
		return nil, fmt.Errorf("ml fraud: no predictions returned")
	}
	return &FraudResponse{
		Score:          apiResp.Predictions[0],
		ModelVersion:   apiResp.ModelVersion,
		DataProvenance: apiResp.DataProvenance,
		Shadow:         apiResp.Shadow,
		ShadowScore:    firstOrZero(apiResp.ShadowScores),
		ShadowVersion:  apiResp.ShadowVersion,
	}, nil
}

// ------------------------------------------------------------------ demand scoring

type demandPayload struct {
	Records  []DemandRecord `json:"records"`
	TenantID string         `json:"tenant_id,omitempty"`
	EntityID string         `json:"entity_id,omitempty"`
	Shadow   bool           `json:"shadow,omitempty"`
}

type demandAPIResponse struct {
	Predictions    []float64 `json:"predictions"`
	ModelVersion   string    `json:"model_version"`
	DataProvenance string    `json:"data_provenance"`
	Shadow         bool      `json:"shadow"`
	ShadowScores   []float64 `json:"shadow_scores,omitempty"`
	ShadowVersion  string    `json:"shadow_version,omitempty"`
	Error          string    `json:"error,omitempty"`
}

// ScoreDemand calls /ml/score/demand with a single record.
// Returns ErrMLUnavailable when the service is down or unconfigured.
func (c *Client) ScoreDemand(ctx context.Context, tenantID, entityID string, rec DemandRecord, shadow bool) (*DemandResponse, error) {
	var apiResp demandAPIResponse
	if err := c.post(ctx, "/ml/score/demand", demandPayload{
		Records:  []DemandRecord{rec},
		TenantID: tenantID,
		EntityID: entityID,
		Shadow:   shadow,
	}, &apiResp); err != nil {
		return nil, err
	}
	if len(apiResp.Predictions) == 0 {
		return nil, fmt.Errorf("ml demand: no predictions returned")
	}
	return &DemandResponse{
		Score:          apiResp.Predictions[0],
		ModelVersion:   apiResp.ModelVersion,
		DataProvenance: apiResp.DataProvenance,
		Shadow:         apiResp.Shadow,
		ShadowScore:    firstOrZero(apiResp.ShadowScores),
		ShadowVersion:  apiResp.ShadowVersion,
	}, nil
}

func firstOrZero(v []float64) float64 {
	if len(v) > 0 {
		return v[0]
	}
	return 0
}

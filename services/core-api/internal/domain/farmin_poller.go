package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"concierge-engine/services/core-api/internal/partnerbridge"
)

// FarmInPoller polls LiveryOS for in-flight farmed booking status and applies
// transitions through the SAME idempotent projection path the webhook uses.
type FarmInPoller struct {
	bridge     FarmInBridge
	projector  *partnerbridge.Projector
	store      FarmInRecordStore
	http       partnerbridge.HTTPClient
	baseURL    string
	partnerKey string
	tenantKeys map[string]string // business id -> its own partner key
	keyLookup  func(string) string
	interval   time.Duration
	clock      func() time.Time
	disabled   bool
	lastError  string
}

// NewFarmInPoller creates a poller. If baseURL or partnerKey are empty the
// poller is disabled — it refuses to start and IsDisabled reports true.
func NewFarmInPoller(baseURL, partnerKey string, projector *partnerbridge.Projector, store FarmInRecordStore, hc partnerbridge.HTTPClient, clock func() time.Time) (*FarmInPoller, error) {
	if baseURL == "" || partnerKey == "" {
		return &FarmInPoller{disabled: true}, nil
	}
	if projector == nil {
		return nil, fmt.Errorf("farmin poller: projector required")
	}
	if hc == nil {
		hc = http.DefaultClient
	}
	if clock == nil {
		clock = time.Now
	}
	return &FarmInPoller{
		baseURL:    baseURL,
		partnerKey: partnerKey,
		projector:  projector,
		store:      store,
		http:       hc,
		interval:   30 * time.Second,
		clock:      clock,
	}, nil
}

func (p *FarmInPoller) IsDisabled() bool  { return p.disabled }
func (p *FarmInPoller) LastError() string { return p.lastError }

// Run blocks, polling on interval until ctx is cancelled.
func (p *FarmInPoller) Run(ctx context.Context) {
	if p.disabled {
		return
	}
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.poll(ctx)
		}
	}
}

func (p *FarmInPoller) poll(ctx context.Context) {
	if p.store == nil {
		return
	}
	// In-memory store iteration: scan all records for in-flight bookings.
	// Postgres impl would query WHERE status NOT IN ('settled','cancelled').
	var recs []*FarmInRecord
	if pg, ok := p.store.(interface{ AllFarmInRecords() []*FarmInRecord }); ok {
		recs = pg.AllFarmInRecords()
	} else {
		// For in-memory store we need a way to list all records.
		// The memory store doesn't expose this directly, so we use a type assertion
		// to the underlying map store if available.
		recs = p.allRecords()
	}
	for _, rec := range recs {
		if rec == nil || rec.BookingID == "" {
			continue
		}
		// Skip settled bookings
		if proj, ok := p.projector.Store().GetFarmIn(rec.BookingID); ok && proj.Status == partnerbridge.FarmInSettled {
			continue
		}
		if err := p.pollOne(ctx, rec); err != nil {
			p.lastError = fmt.Sprintf("booking %s: %v", rec.BookingID, err)
		}
	}
}

func (p *FarmInPoller) allRecords() []*FarmInRecord {
	// Fallback for non-postgres stores: we can't easily enumerate without
	// adding a method to the interface. Return empty for now — the poller
	// is primarily useful with Postgres-backed record stores.
	return nil
}

// WithTenantKeys makes the poller ask about a business's bookings with
// that business's own partner key (LiveryOS scopes bookings by tenant).
func (p *FarmInPoller) WithTenantKeys(keys map[string]string) *FarmInPoller {
	p.tenantKeys = keys
	return p
}

// WithKeyLookup adds keys that appear while running (businesses connected to LiveryOS after start-up).
func (p *FarmInPoller) WithKeyLookup(f func(tenantID string) string) *FarmInPoller {
	p.keyLookup = f
	return p
}

func (p *FarmInPoller) keyFor(tenantID string) string {
	if k, ok := p.tenantKeys[tenantID]; ok && k != "" {
		return k
	}
	if p.keyLookup != nil {
		if k := p.keyLookup(tenantID); k != "" {
			return k
		}
	}
	return p.partnerKey
}

func (p *FarmInPoller) pollOne(ctx context.Context, rec *FarmInRecord) error {
	status, err := p.fetchStatus(ctx, rec.BookingID, p.keyFor(rec.TenantID))
	if err != nil {
		return err
	}
	// Build a synthetic event and apply through the same projector path.
	ev := &partnerbridge.Event{
		EventID:    "poller-" + rec.BookingID + "-" + p.clock().UTC().Format(time.RFC3339),
		Type:       "trip.status_changed",
		Tenant:     rec.TenantID,
		OccurredAt: p.clock().UTC().Format(time.RFC3339),
		Payload:    mustJSON(map[string]any{"booking_id": rec.BookingID, "status": status, "source": "poller"}),
	}
	if status == "assigned" || status == "trip_assigned" {
		ev.Type = "trip.assigned"
		ev.Payload = mustJSON(map[string]any{"booking_id": rec.BookingID, "driver_id": "poller-unknown", "source": "poller"})
	} else if status == "settled" || status == "invoice.paid" {
		ev.Type = "invoice.paid"
		ev.Payload = mustJSON(map[string]any{"booking_id": rec.BookingID, "invoice_id": "poller-unknown", "amount_minor": rec.AmountMinor, "currency": rec.Currency, "source": "poller"})
	}
	if err := p.projector.Apply(ev); err != nil {
		return fmt.Errorf("projector apply: %w", err)
	}
	return nil
}

func (p *FarmInPoller) fetchStatus(ctx context.Context, bookingID, key string) (string, error) {
	url := fmt.Sprintf("%s/api/partner/bookings/%s/status", p.baseURL, bookingID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Api-Key", key)
	resp, err := p.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	var out struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return out.Status, nil
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

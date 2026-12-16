package domain

// Farm-in orchestration (Phase AG): when a ServiceRequest item is
// transport work CE does not fulfill with its own supply, the item is
// farmed into LiveryOS through the partner edge — quote first (unpriced
// demand is never farmed), then booking with a deterministic idempotency
// key so any retry replays instead of double-booking.
//
// Status comes from the shared partnerbridge projection store — the same
// store the LiveryOS webhook folds events into (wired in main). If the
// webhook is not wired the status honestly stays at the booking
// response's "created" — we never claim progression we have not seen.
//
// Durability note: records are in-memory here; the LiveryOS side is the
// system of record (a CE restart can re-derive state by replaying the
// SAME deterministic idempotency key — the booking replays, never
// duplicates). A Postgres record store can replace the map without
// changing the contract.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/partnerbridge"
)

// FarmInBridge is the supply-edge client (*partnerbridge.Client in prod).
type FarmInBridge interface {
	RequestQuote(ctx context.Context, q *partnerbridge.QuoteRequest) (*partnerbridge.Quote, error)
	CreateBooking(ctx context.Context, b *partnerbridge.BookingRequest) (*partnerbridge.Booking, error)
}

// farmableVerticals maps CE item verticals to LiveryOS service types.
// Anything else (restaurant, spa, tickets…) is CE's own supply and must
// never be farmed into the chauffeur network.
var farmableVerticals = map[string]string{
	"CHAUFFEUR_POINT_TO_POINT": "transport",
	"CHAUFFEUR_HOURLY":         "transport",
	"AIRPORT_MEET_GREET":       "transport",
	"transport":                "transport",
	"chauffeur":                "transport",
	"multi_service":            "multi_service",
}

// FarmInRecord links one CE request item to one LiveryOS booking.
type FarmInRecord struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id"`
	RequestID   string    `json:"request_id"`
	ItemID      string    `json:"item_id"`
	QuoteID     string    `json:"quote_id"`
	BookingID   string    `json:"booking_id"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	CreatedAt   time.Time `json:"created_at"`
}

// FarmInView is a record plus its live supply-side status.
type FarmInView struct {
	FarmInRecord
	Status string `json:"status"` // booking_created | trip_assigned | settled | created
}

// FarmInRecordStore persists request/item -> booking links (Phase 75).
// Nil = in-memory (dev/tests); production wires the Postgres impl so a
// restart never re-farms or loses the link.
type FarmInRecordStore interface {
	// GetFarmInRecord returns (record, found).
	GetFarmInRecord(tenantID, requestID, itemID string) (*FarmInRecord, bool)
	PutFarmInRecord(rec *FarmInRecord) error
	FarmInRecords(tenantID, requestID string) []*FarmInRecord
}

type FarmInService struct {
	bridge      FarmInBridge
	market      string
	currency    string
	projections partnerbridge.ProjectionStore
	store       FarmInRecordStore // nil -> in-memory map

	mu      sync.Mutex
	records map[string]*FarmInRecord // key: tenant + "/" + request + "/" + item
	links   map[string]farmLink      // business id -> its own LiveryOS connection
}

// farmLink is one business's own LiveryOS connection (key + market).
type farmLink struct {
	bridge   FarmInBridge
	currency string
}

// AddBusinessLink gives one business its own LiveryOS connection, e.g. a
// Portuguese business quoting in EUR through LiveryOS's Lisbon tenant.
// Businesses without one use the default bridge and market.
func (s *FarmInService) AddBusinessLink(tenantID string, bridge FarmInBridge, market string) error {
	currency, ok := partnerbridge.MarketCurrency[market]
	if !ok {
		return fmt.Errorf("farmin: unknown market %q for business %s", market, tenantID)
	}
	if bridge == nil || tenantID == "" {
		return errors.New("farmin: business link needs a business id and a bridge")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.links == nil {
		s.links = map[string]farmLink{}
	}
	s.links[tenantID] = farmLink{bridge: bridge, currency: currency}
	return nil
}

func (s *FarmInService) linkFor(tenantID string) (FarmInBridge, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.links[tenantID]; ok {
		return l.bridge, l.currency
	}
	return s.bridge, s.currency
}

func NewFarmInService(bridge FarmInBridge, market string,
	projections partnerbridge.ProjectionStore,
	recordStore ...FarmInRecordStore) (*FarmInService, error) {
	if bridge == nil {
		return nil, fmt.Errorf("farmin: bridge client required — unconfigured farm-in must be absent, not silent")
	}
	currency, ok := partnerbridge.MarketCurrency[market]
	if !ok {
		return nil, fmt.Errorf("farmin: unknown market %q", market)
	}
	if projections == nil {
		return nil, fmt.Errorf("farmin: projection store required — status must come from verified events, not wishes")
	}
	s := &FarmInService{bridge: bridge, market: market, currency: currency,
		projections: projections, records: map[string]*FarmInRecord{}}
	if len(recordStore) > 0 {
		s.store = recordStore[0]
	}
	return s, nil
}

// FarmItem farms one request item into LiveryOS. Idempotent per item:
// the same (request, item) returns the same record, and the booking's
// deterministic idempotency key makes even a post-crash retry replay.
func (s *FarmInService) FarmItem(ctx context.Context, tenantID string,
	sr *model.ServiceRequest, itemID string) (*FarmInRecord, error) {
	if sr == nil {
		return nil, errors.New("farmin: request required")
	}
	key := tenantID + "/" + sr.ID + "/" + itemID
	s.mu.Lock()
	if existing, ok := s.records[key]; ok {
		s.mu.Unlock()
		return existing, nil
	}
	s.mu.Unlock()
	if s.store != nil {
		if existing, ok := s.store.GetFarmInRecord(tenantID, sr.ID, itemID); ok {
			return existing, nil // durable replay (post-restart)
		}
	}

	var item *model.ServiceItem
	for i := range sr.Items {
		if sr.Items[i].ID == itemID {
			item = &sr.Items[i]
			break
		}
	}
	if item == nil {
		return nil, fmt.Errorf("farmin: request %s has no item %q", sr.ID, itemID)
	}
	serviceType, ok := farmableVerticals[item.Vertical]
	if !ok {
		return nil, fmt.Errorf("farmin: vertical %q is not farmable transport work — only transport/chauffeur/multi_service farm into LiveryOS", item.Vertical)
	}
	if item.PickupAddress == "" || item.DropoffAddress == "" {
		return nil, fmt.Errorf("farmin: item %s needs pickup AND dropoff — unlocated demand is never farmed", itemID)
	}
	passengers := item.Passengers
	if passengers <= 0 {
		passengers = 1
	}
	correlation := sr.ID + ":" + item.ID
	idemSum := sha256.Sum256([]byte("farm-in:" + key))
	idemKey := "fi-" + hex.EncodeToString(idemSum[:])[:32]

	bridge, currency := s.linkFor(tenantID)
	quote, err := bridge.RequestQuote(ctx, &partnerbridge.QuoteRequest{
		Pickup:        item.PickupAddress,
		Dropoff:       item.DropoffAddress,
		PickupAt:      time.Unix(item.PickupAt, 0).UTC().Format(time.RFC3339),
		Passengers:    passengers,
		ServiceType:   serviceType,
		Currency:      currency,
		CorrelationID: correlation,
		PickupLat:     coord(item.PickupLat, item.PickupLng, true),
		PickupLng:     coord(item.PickupLat, item.PickupLng, false),
		DropoffLat:    coord(item.DropoffLat, item.DropoffLng, true),
		DropoffLng:    coord(item.DropoffLat, item.DropoffLng, false),
	})
	if err != nil {
		return nil, fmt.Errorf("farmin: quote: %w", err)
	}
	booking, err := bridge.CreateBooking(ctx, &partnerbridge.BookingRequest{
		QuoteID: quote.QuoteID, CorrelationID: correlation,
		IdempotencyKey: idemKey,
	})
	if err != nil {
		return nil, fmt.Errorf("farmin: booking: %w", err)
	}

	rec := &FarmInRecord{
		ID: "fi_" + idemKey[3:19], TenantID: tenantID,
		RequestID: sr.ID, ItemID: itemID,
		QuoteID: quote.QuoteID, BookingID: booking.BookingID,
		AmountMinor: quote.AmountMinor, Currency: quote.Currency,
		CreatedAt: time.Now().UTC(),
	}
	s.mu.Lock()
	// a concurrent call may have won the race — replay its record
	if existing, ok := s.records[key]; ok {
		s.mu.Unlock()
		return existing, nil
	}
	s.records[key] = rec
	s.mu.Unlock()
	if s.store != nil {
		if err := s.store.PutFarmInRecord(rec); err != nil {
			return nil, fmt.Errorf("farmin: persist record: %w", err)
		}
	}
	return rec, nil
}

// ListForRequest returns farm-ins for a request with live status folded
// from the verified-event projection (falls back to "created" when the
// webhook has not delivered yet — honest, never invented progression).
func (s *FarmInService) ListForRequest(tenantID, requestID string) []*FarmInView {
	var recs []*FarmInRecord
	if s.store != nil {
		recs = s.store.FarmInRecords(tenantID, requestID)
	} else {
		s.mu.Lock()
		for _, rec := range s.records {
			if rec.TenantID == tenantID && rec.RequestID == requestID {
				recs = append(recs, rec)
			}
		}
		s.mu.Unlock()
	}
	var out []*FarmInView
	for _, rec := range recs {
		out = append(out, &FarmInView{FarmInRecord: *rec,
			Status: s.statusOf(rec.BookingID)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *FarmInService) statusOf(bookingID string) string {
	if p, ok := s.projections.GetFarmIn(bookingID); ok {
		return string(p.Status)
	}
	return "created" // booking acked, no lifecycle events seen yet
}

// farmInByBooking is the optional store capability TenantForBooking uses
// (the Postgres store has it; a store without it falls back to memory).
type farmInByBooking interface {
	FarmInRecordByBooking(bookingID string) (*FarmInRecord, bool)
}

// TenantForBooking returns the CE business that farmed a LiveryOS booking
// in. LiveryOS events carry LiveryOS's own tenant label, never a CE id, so
// reverse-seam events (incidents) resolve their business through this.
func (s *FarmInService) TenantForBooking(bookingID string) (string, bool) {
	if bookingID == "" {
		return "", false
	}
	s.mu.Lock()
	for _, r := range s.records {
		if r.BookingID == bookingID {
			s.mu.Unlock()
			return r.TenantID, true
		}
	}
	s.mu.Unlock()
	if bs, ok := s.store.(farmInByBooking); ok {
		if r, found := bs.FarmInRecordByBooking(bookingID); found {
			return r.TenantID, true
		}
	}
	return "", false
}

// FarmInDetail is what the dispatch desk shows for an item handed to
// LiveryOS: LiveryOS's booking, its price to us, and how far it has got
// (from LiveryOS's own events, never assumed).
type FarmInDetail struct {
	BookingID    string `json:"booking_id"`
	Status       string `json:"status"` // created | booking_created | trip_assigned | settled
	AmountMinor  int64  `json:"amount_minor"`
	Currency     string `json:"currency"`
	VehiclePlate string `json:"vehicle_plate,omitempty"`
	InvoiceID    string `json:"invoice_id,omitempty"`
}

// DetailForItem returns the LiveryOS hand-off of one request item, if any.
// DetailsForItems is DetailForItem for a page of requests: keys are
// requestID+"/"+itemID. Records not cached in memory are read in one query
// when the store can batch, else one by one.
func (s *FarmInService) DetailsForItems(tenantID string, keys map[string][2]string) map[string]*FarmInDetail {
	out := make(map[string]*FarmInDetail, len(keys))
	recs := make(map[string]*FarmInRecord, len(keys))
	var missing []string
	s.mu.Lock()
	for k, ri := range keys {
		if rec, ok := s.records[tenantID+"/"+ri[0]+"/"+ri[1]]; ok && rec != nil {
			recs[k] = rec
		} else {
			missing = append(missing, ri[0])
		}
	}
	s.mu.Unlock()
	if len(missing) > 0 && s.store != nil {
		if b, ok := s.store.(interface {
			FarmInRecordsForRequests(tenantID string, requestIDs []string) []*FarmInRecord
		}); ok {
			for _, rec := range b.FarmInRecordsForRequests(tenantID, missing) {
				k := rec.RequestID + "/" + rec.ItemID
				if _, want := keys[k]; want && recs[k] == nil {
					recs[k] = rec
				}
			}
		} else {
			for k, ri := range keys {
				if recs[k] == nil {
					if rec, ok := s.store.GetFarmInRecord(tenantID, ri[0], ri[1]); ok {
						recs[k] = rec
					}
				}
			}
		}
	}
	for k, rec := range recs {
		d := &FarmInDetail{BookingID: rec.BookingID, Status: "created",
			AmountMinor: rec.AmountMinor, Currency: rec.Currency}
		if p, found := s.projections.GetFarmIn(rec.BookingID); found {
			d.Status, d.VehiclePlate, d.InvoiceID = string(p.Status), p.VehiclePlate, p.InvoiceID
		}
		out[k] = d
	}
	return out
}

func (s *FarmInService) DetailForItem(tenantID, requestID, itemID string) (*FarmInDetail, bool) {
	s.mu.Lock()
	rec, ok := s.records[tenantID+"/"+requestID+"/"+itemID]
	s.mu.Unlock()
	if !ok && s.store != nil {
		rec, ok = s.store.GetFarmInRecord(tenantID, requestID, itemID)
	}
	if !ok || rec == nil {
		return nil, false
	}
	d := &FarmInDetail{BookingID: rec.BookingID, Status: "created",
		AmountMinor: rec.AmountMinor, Currency: rec.Currency}
	if p, found := s.projections.GetFarmIn(rec.BookingID); found {
		d.Status, d.VehiclePlate, d.InvoiceID = string(p.Status), p.VehiclePlate, p.InvoiceID
	}
	return d, true
}

// coord: one half of a known point (lat when wantLat), nil when the point is unknown (0,0 or out of range).
func coord(lat, lng float64, wantLat bool) *float64 {
	if (lat == 0 && lng == 0) || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return nil
	}
	if wantLat {
		return &lat
	}
	return &lng
}

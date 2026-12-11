package search

import (
	"context"

	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/store"
)

// Indexer wraps a store.Store and indexes mutating writes into OpenSearch.
// It is advisory: an indexing failure is logged but never blocks the write.
type Indexer struct {
	store.Store
	client *Client
}

// NewIndexer returns a store wrapper that indexes on write. If client is nil
// the wrapper is a no-op pass-through.
func NewIndexer(st store.Store, client *Client) store.Store {
	if client == nil {
		return st
	}
	return &Indexer{Store: st, client: client}
}

// IndexDocument is the hook exposed for domain-level bulk reindex.
func (i *Indexer) IndexDocument(ctx context.Context, doc *Document) error {
	if i.client == nil {
		return ErrNotConfigured
	}
	return i.client.Index(ctx, doc)
}

// BulkIndexDocuments bulk-indexes documents for backfill.
func (i *Indexer) BulkIndexDocuments(ctx context.Context, docs []*Document) error {
	if i.client == nil {
		return ErrNotConfigured
	}
	return i.client.BulkIndex(ctx, docs)
}

func (i *Indexer) Clients() store.ClientStore {
	return &indexingClientStore{ClientStore: i.Store.Clients(), client: i.client}
}

func (i *Indexer) Bookings() store.BookingStore {
	return &indexingBookingStore{BookingStore: i.Store.Bookings(), client: i.client}
}

func (i *Indexer) Cases() store.CaseStore {
	return &indexingCaseStore{CaseStore: i.Store.Cases(), client: i.client}
}

type indexingClientStore struct {
	store.ClientStore
	client *Client
}

func (s *indexingClientStore) Upsert(ctx context.Context, c *model.Client) error {
	if err := s.ClientStore.Upsert(ctx, c); err != nil {
		return err
	}
	_ = s.client.Index(ctx, clientDoc(c))
	return nil
}

type indexingBookingStore struct {
	store.BookingStore
	client *Client
}

func (s *indexingBookingStore) Create(ctx context.Context, b *model.Booking) error {
	if err := s.BookingStore.Create(ctx, b); err != nil {
		return err
	}
	_ = s.client.Index(ctx, bookingDoc(b))
	return nil
}

type indexingCaseStore struct {
	store.CaseStore
	client *Client
}

func (s *indexingCaseStore) Create(ctx context.Context, c *model.Case) error {
	if err := s.CaseStore.Create(ctx, c); err != nil {
		return err
	}
	_ = s.client.Index(ctx, caseDoc(c))
	return nil
}

func (s *indexingCaseStore) Update(ctx context.Context, c *model.Case) error {
	if err := s.CaseStore.Update(ctx, c); err != nil {
		return err
	}
	_ = s.client.Index(ctx, caseDoc(c))
	return nil
}

func clientDoc(c *model.Client) *Document {
	title := c.FullName
	if title == "" {
		title = c.Phone
	}
	return &Document{
		ID:       c.ID,
		TenantID: c.TenantID,
		Type:     "client",
		Title:    title,
		Body:     c.Email,
		Fields: map[string]any{
			"phone": c.Phone,
			"email": c.Email,
			"kyc_status": c.KYCStatus,
		},
	}
}

func bookingDoc(b *model.Booking) *Document {
	return &Document{
		ID:       b.ID,
		TenantID: b.TenantID,
		Type:     "booking",
		Title:    b.ID,
		Body:     b.State,
		Fields: map[string]any{
			"request_id": b.RequestID,
			"quote_id":   b.QuoteID,
			"state":      b.State,
		},
	}
}

func caseDoc(c *model.Case) *Document {
	return &Document{
		ID:       c.ID,
		TenantID: c.TenantID,
		Type:     "case",
		Title:    c.Title,
		Body:     c.Summary,
		Fields: map[string]any{
			"kind":     c.Kind,
			"priority": c.Priority,
			"state":    c.State,
			"client_id": c.ClientID,
		},
	}
}

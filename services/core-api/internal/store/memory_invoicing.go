package store

import (
	"context"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) Invoicing() InvoicingStore { return &memInvoicing{m} }

type memInvoicing struct{ m *memory }

func (s *memInvoicing) init() {
	if s.m.billing == nil {
		s.m.billing, s.m.invoiceRefs = map[string]model.BillingDetails{}, map[string]model.InvoiceRef{}
	}
}

func (s *memInvoicing) PutBilling(_ context.Context, b *model.BillingDetails) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	s.m.billing[b.TenantID+"/"+b.PartyID] = *b
	return nil
}

func (s *memInvoicing) Billing(_ context.Context, tenantID, partyID string) (*model.BillingDetails, error) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	b, ok := s.m.billing[tenantID+"/"+partyID]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	return &b, nil
}

func (s *memInvoicing) ListBilling(_ context.Context, tenantID string) ([]model.BillingDetails, error) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	out := []model.BillingDetails{}
	for _, b := range s.m.billing {
		if b.TenantID == tenantID {
			out = append(out, b)
		}
	}
	return out, nil
}

func (s *memInvoicing) PutRef(_ context.Context, r *model.InvoiceRef) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	s.m.invoiceRefs[r.TenantID+"/"+r.DocKind+"/"+r.DocID] = *r
	return nil
}

func (s *memInvoicing) Refs(_ context.Context, tenantID, docKind string) ([]model.InvoiceRef, error) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	out := []model.InvoiceRef{}
	for _, r := range s.m.invoiceRefs {
		if r.TenantID == tenantID && (docKind == "" || r.DocKind == docKind) {
			out = append(out, r)
		}
	}
	return out, nil
}

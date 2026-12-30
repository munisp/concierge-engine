package store

// Phase 66: in-memory bill-to-desk folio store — one folio per
// (tenant, partner, period, currency); accrual upserts the OPEN folio.

import (
	"context"
	"sort"
	"sync"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) Folios() FolioStore { return &memFolios{m} }

type memFolios struct{ m *memory }

func folioKey(tenantID, partnerID, period, currency string) string {
	return tenantID + "/" + partnerID + "/" + period + "/" + currency
}

func copyFolio(f *model.Folio) model.Folio {
	cp := *f
	cp.Lines = append([]model.FolioLine(nil), f.Lines...)
	cp.Reminders = append([]model.FolioReminder(nil), f.Reminders...)
	cp.Payments = append([]model.FolioPayment(nil), f.Payments...)
	cp.Deliveries = append([]model.FolioDelivery(nil), f.Deliveries...)
	cp.Credits = append([]model.FolioCredit(nil), f.Credits...)
	cp.Disputes = append([]model.FolioDispute(nil), f.Disputes...)
	cp.Disputed = cp.OpenDispute() != nil
	return cp
}

func (s *memFolios) AccrueLine(_ context.Context, f *model.Folio, line model.FolioLine) (bool, error) {
	key := folioKey(f.TenantID, f.PartnerID, f.Period, f.Currency)
	l := memFolioLock(key) // waits for a Mutate (issue/pay) on the same folio
	l.Lock()
	defer l.Unlock()
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	existing, ok := s.m.folios[key]
	if !ok {
		cp := copyFolio(f)
		cp.Lines = []model.FolioLine{line}
		cp.TotalMinor = line.AmountMinor
		s.m.folios[key] = &cp
		return true, nil
	}
	for _, l := range existing.Lines {
		if l.BookingID == line.BookingID {
			return false, nil // idempotent: one booking bills once
		}
	}
	if existing.State != model.FolioOpen {
		return false, httpx.ErrConflict // never accrue onto an issued/settled folio
	}
	existing.Lines = append(existing.Lines, line)
	existing.TotalMinor += line.AmountMinor
	return false, nil
}

func (s *memFolios) ListForPartner(_ context.Context, tenantID, partnerID string) ([]model.Folio, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.Folio{}
	for _, f := range s.m.folios {
		if f.TenantID == tenantID && f.PartnerID == partnerID {
			out = append(out, copyFolio(f))
		}
	}
	sort.Slice(out, func(i, j int) bool { // newest period first, then currency
		if out[i].Period != out[j].Period {
			return out[i].Period > out[j].Period
		}
		return out[i].Currency < out[j].Currency
	})
	return out, nil
}

func (s *memFolios) Get(_ context.Context, tenantID, id string) (*model.Folio, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	for _, f := range s.m.folios {
		if f.TenantID == tenantID && f.ID == id {
			cp := copyFolio(f)
			return &cp, nil
		}
	}
	return nil, httpx.ErrNotFound
}

func (s *memFolios) Update(_ context.Context, f *model.Folio) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	key := folioKey(f.TenantID, f.PartnerID, f.Period, f.Currency)
	existing, ok := s.m.folios[key]
	if !ok || existing.ID != f.ID {
		return httpx.ErrNotFound
	}
	cp := copyFolio(f)
	if cp.Lines == nil {
		cp.Lines = existing.Lines // state transitions never drop the lines
	}
	if cp.Reminders == nil {
		cp.Reminders = existing.Reminders // …nor the dunning ledger (Phase 67)
	}
	if cp.Payments == nil {
		cp.Payments = existing.Payments // …nor the payment ledger (Phase 70)
	}
	if cp.Deliveries == nil {
		cp.Deliveries = existing.Deliveries // …nor the delivery ledger (Phase 71)
	}
	if cp.Credits == nil {
		cp.Credits = existing.Credits // …nor the credit ledger (Phase 73)
	}
	if cp.Disputes == nil {
		cp.Disputes = existing.Disputes // …nor the disputes (DDPortugal FIN-06)
	}
	s.m.folios[key] = &cp
	return nil
}

// memFolioLocks serialises Mutate (and accrual) per folio. It is separate
// from m.mu because fn may post to the ledger, which takes m.mu itself.
var memFolioLocks sync.Map // folioKey -> *sync.Mutex

func memFolioLock(key string) *sync.Mutex {
	l, _ := memFolioLocks.LoadOrStore(key, &sync.Mutex{})
	return l.(*sync.Mutex)
}

func (s *memFolios) keyOf(tenantID, id string) (string, bool) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	for k, f := range s.m.folios {
		if f.TenantID == tenantID && f.ID == id {
			return k, true
		}
	}
	return "", false
}

func (s *memFolios) SetLineAmount(ctx context.Context, tenantID, folioID, bookingID string, amountMinor int64) error {
	found := false
	_, err := s.Mutate(ctx, tenantID, folioID, func(f *model.Folio) error {
		if f.State != model.FolioOpen {
			return httpx.ErrConflict
		}
		setLine(f, bookingID, amountMinor, &found)
		if !found {
			return httpx.ErrNotFound
		}
		return nil
	})
	return err
}

// setLine sets one booking's line amount and recomputes the total.
func setLine(f *model.Folio, bookingID string, amountMinor int64, found *bool) {
	var total int64
	for i := range f.Lines {
		if f.Lines[i].BookingID == bookingID {
			f.Lines[i].AmountMinor = amountMinor
			*found = true
		}
		total += f.Lines[i].AmountMinor
	}
	f.TotalMinor = total
}

func (s *memFolios) Mutate(ctx context.Context, tenantID, id string, fn func(f *model.Folio) error) (*model.Folio, error) {
	key, ok := s.keyOf(tenantID, id)
	if !ok {
		return nil, httpx.ErrNotFound
	}
	l := memFolioLock(key)
	l.Lock()
	defer l.Unlock()
	f, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if err := fn(f); err != nil {
		return nil, err
	}
	s.m.mu.Lock()
	cp := copyFolio(f)
	s.m.folios[key] = &cp
	s.m.mu.Unlock()
	return f, nil
}

func (s *memFolios) AppendReminder(_ context.Context, tenantID, id string, r model.FolioReminder) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	for _, f := range s.m.folios {
		if f.TenantID == tenantID && f.ID == id {
			f.Reminders = append(f.Reminders, r)
			return nil
		}
	}
	return httpx.ErrNotFound
}

func (s *memFolios) AppendDelivery(_ context.Context, tenantID, id string, d model.FolioDelivery) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	for _, f := range s.m.folios {
		if f.TenantID == tenantID && f.ID == id {
			f.Deliveries = append(f.Deliveries, d)
			return nil
		}
	}
	return httpx.ErrNotFound
}

// ListIssued (Phase 67): every unpaid statement, oldest issue first.
func (s *memFolios) ListIssued(_ context.Context, tenantID string) ([]model.Folio, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.Folio{}
	for _, f := range s.m.folios {
		if f.TenantID == tenantID && f.State == model.FolioIssued {
			out = append(out, copyFolio(f))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IssuedAt.Before(out[j].IssuedAt) })
	return out, nil
}

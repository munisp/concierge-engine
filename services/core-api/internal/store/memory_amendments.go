package store

import (
	"context"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) Amendments() AmendmentStore { return &memAmendments{m} }

type memAmendments struct{ m *memory }

func (s *memAmendments) Add(_ context.Context, a *model.BookingAmendment) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	cp := *a
	cp.Changes = append([]model.AmendmentChange(nil), a.Changes...)
	s.m.amendments = append(s.m.amendments, cp)
	return nil
}

func (s *memAmendments) ForBooking(_ context.Context, tenantID, bookingID string) ([]model.BookingAmendment, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.BookingAmendment{}
	for _, a := range s.m.amendments {
		if a.TenantID == tenantID && a.BookingID == bookingID {
			out = append(out, a)
		}
	}
	return out, nil
}

func (s *memAmendments) CountSince(_ context.Context, tenantID string, from time.Time) (map[string]int, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := map[string]int{}
	for _, a := range s.m.amendments {
		if a.TenantID == tenantID && !a.CreatedAt.Before(from) {
			out[a.BookingID]++
		}
	}
	return out, nil
}

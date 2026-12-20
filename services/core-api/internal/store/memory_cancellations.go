package store

import (
	"context"
	"sort"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) Cancellations() CancellationStore { return &memCancellations{m} }

type memCancellations struct{ m *memory }

func (s *memCancellations) Create(_ context.Context, c *model.CancellationCharge) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	k := c.TenantID + "/" + c.BookingID
	if _, ok := s.m.cancellations[k]; ok {
		return httpx.ErrConflict
	}
	cp := *c
	s.m.cancellations[k] = &cp
	return nil
}

func (s *memCancellations) Get(_ context.Context, tenantID, bookingID string) (*model.CancellationCharge, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	c, ok := s.m.cancellations[tenantID+"/"+bookingID]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	cp := *c
	return &cp, nil
}

func (s *memCancellations) List(_ context.Context, tenantID string) ([]model.CancellationCharge, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.CancellationCharge{}
	for _, c := range s.m.cancellations {
		if c.TenantID == tenantID {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

package store

import (
	"context"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) TripAcks() TripAckStore { return &memTripAcks{m} }

type memTripAcks struct{ m *memory }

func (s *memTripAcks) Create(_ context.Context, a *model.TripAck) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	k := a.TenantID + "/" + a.AssignmentID
	if _, ok := s.m.tripAcks[k]; ok {
		return httpx.ErrConflict
	}
	cp := *a
	s.m.tripAcks[k] = &cp
	return nil
}

func (s *memTripAcks) Get(_ context.Context, tenantID, assignmentID string) (*model.TripAck, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	a, ok := s.m.tripAcks[tenantID+"/"+assignmentID]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	cp := *a
	return &cp, nil
}

func (s *memTripAcks) List(_ context.Context, tenantID string) ([]model.TripAck, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.TripAck{}
	for _, a := range s.m.tripAcks {
		if a.TenantID == tenantID {
			out = append(out, *a)
		}
	}
	return out, nil
}

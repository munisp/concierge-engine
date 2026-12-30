package store

import (
	"context"
	"sort"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) LiveryOSLinks() LiveryOSLinkStore { return &memLiveryLinks{m} }

type memLiveryLinks struct{ m *memory }

func (s *memLiveryLinks) Put(_ context.Context, l *model.LiveryOSLink) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	for id, o := range s.m.liveryLinks {
		if o.FleetID == l.FleetID && id != l.TenantID {
			return httpx.ErrConflict
		}
	}
	cp := *l
	s.m.liveryLinks[l.TenantID] = &cp
	return nil
}

func (s *memLiveryLinks) Get(_ context.Context, tenantID string) (*model.LiveryOSLink, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	l, ok := s.m.liveryLinks[tenantID]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	cp := *l
	return &cp, nil
}

func (s *memLiveryLinks) ByFleet(_ context.Context, fleetID string) (*model.LiveryOSLink, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	for _, l := range s.m.liveryLinks {
		if l.FleetID == fleetID {
			cp := *l
			return &cp, nil
		}
	}
	return nil, httpx.ErrNotFound
}

func (s *memLiveryLinks) List(_ context.Context) ([]model.LiveryOSLink, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.LiveryOSLink{}
	for _, l := range s.m.liveryLinks {
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

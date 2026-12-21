package store

import (
	"context"
	"sort"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) Incentives() IncentiveStore { return &memIncentives{m} }

type memIncentives struct{ m *memory }

func (s *memIncentives) PutTarget(_ context.Context, t *model.PartnerTarget) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	cp := *t
	s.m.targets[t.TenantID+"/"+t.PartnerID+"/"+t.Period] = &cp
	return nil
}

func (s *memIncentives) DeleteTarget(_ context.Context, tenantID, partnerID, period string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	k := tenantID + "/" + partnerID + "/" + period
	if _, ok := s.m.targets[k]; !ok {
		return httpx.ErrNotFound
	}
	delete(s.m.targets, k)
	return nil
}

func (s *memIncentives) Targets(_ context.Context, tenantID, period string) ([]model.PartnerTarget, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.PartnerTarget{}
	for _, t := range s.m.targets {
		if t.TenantID == tenantID && (period == "" || t.Period == period) {
			out = append(out, *t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Period+out[i].PartnerID < out[j].Period+out[j].PartnerID })
	return out, nil
}

func (s *memIncentives) AddAward(_ context.Context, a *model.IncentiveAward) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	k := a.TenantID + "/" + a.PartnerID + "/" + a.Period
	if _, ok := s.m.awards[k]; ok {
		return httpx.ErrConflict
	}
	cp := *a
	s.m.awards[k] = &cp
	return nil
}

func (s *memIncentives) UpdateAward(_ context.Context, a *model.IncentiveAward) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	k := a.TenantID + "/" + a.PartnerID + "/" + a.Period
	if cur, ok := s.m.awards[k]; !ok || cur.ID != a.ID {
		return httpx.ErrNotFound
	}
	cp := *a
	s.m.awards[k] = &cp
	return nil
}

func (s *memIncentives) Awards(_ context.Context, tenantID, period string) ([]model.IncentiveAward, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.IncentiveAward{}
	for _, a := range s.m.awards {
		if a.TenantID == tenantID && (period == "" || a.Period == period) {
			out = append(out, *a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

package store

import (
	"context"
	"sort"
	"strings"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) Registrations() RegistrationStore { return &memRegistrations{m} }

type memRegistrations struct{ m *memory }

func (s *memRegistrations) Create(_ context.Context, r *model.BusinessRegistration) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if _, ok := s.m.registrations[r.ID]; ok {
		return httpx.ErrConflict
	}
	cp := *r
	s.m.registrations[r.ID] = &cp
	return nil
}

func (s *memRegistrations) Get(_ context.Context, id string) (*model.BusinessRegistration, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	r, ok := s.m.registrations[id]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	cp := *r
	return &cp, nil
}

func (s *memRegistrations) Update(_ context.Context, r *model.BusinessRegistration) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if _, ok := s.m.registrations[r.ID]; !ok {
		return httpx.ErrNotFound
	}
	cp := *r
	s.m.registrations[r.ID] = &cp
	return nil
}

func (s *memRegistrations) pick(keep func(*model.BusinessRegistration) bool, limit int) []model.BusinessRegistration {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.BusinessRegistration{}
	for _, r := range s.m.registrations {
		if keep(r) {
			out = append(out, *r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *memRegistrations) List(_ context.Context, status string, limit int) ([]model.BusinessRegistration, error) {
	return s.pick(func(r *model.BusinessRegistration) bool { return status == "" || r.Status == status }, limit), nil
}

func (s *memRegistrations) ByEmail(_ context.Context, email string) ([]model.BusinessRegistration, error) {
	return s.pick(func(r *model.BusinessRegistration) bool { return strings.EqualFold(r.Email, email) }, 0), nil
}

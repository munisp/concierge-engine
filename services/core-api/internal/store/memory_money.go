package store

import (
	"context"
	"sort"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) Money() MoneyStore       { return &memMoney{m} }
func (m *memory) Settings() SettingsStore { return &memSettings{m} }

type memMoney struct{ m *memory }

func (s *memMoney) Add(_ context.Context, e *model.MoneyEntry) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	k := e.TenantID + "/" + e.ID
	if _, ok := s.m.money[k]; ok {
		return httpx.ErrConflict
	}
	cp := *e
	s.m.money[k] = &cp
	return nil
}

func (s *memMoney) List(_ context.Context, tenantID, bookingID string) ([]model.MoneyEntry, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.MoneyEntry{}
	for _, e := range s.m.money {
		if e.TenantID == tenantID && (bookingID == "" || e.BookingID == bookingID) {
			out = append(out, *e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *memMoney) Get(_ context.Context, tenantID, id string) (*model.MoneyEntry, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	e, ok := s.m.money[tenantID+"/"+id]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	cp := *e
	return &cp, nil
}

func (s *memMoney) Delete(_ context.Context, tenantID, id string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if _, ok := s.m.money[tenantID+"/"+id]; !ok {
		return httpx.ErrNotFound
	}
	delete(s.m.money, tenantID+"/"+id)
	return nil
}

type memSettings struct{ m *memory }

func (s *memSettings) Get(_ context.Context, tenantID, name string) ([]byte, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	raw, ok := s.m.settings[tenantID+"/"+name]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	return append([]byte(nil), raw...), nil
}

func (s *memSettings) Put(_ context.Context, tenantID, name string, raw []byte) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.m.settings[tenantID+"/"+name] = append([]byte(nil), raw...)
	return nil
}

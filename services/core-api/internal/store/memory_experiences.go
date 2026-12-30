package store

import (
	"context"
	"sort"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) Experiences() ExperienceStore { return &memExperiences{m} }

type memExperiences struct{ m *memory }

func (s *memExperiences) init() {
	if s.m.supplierTerms == nil {
		s.m.supplierTerms, s.m.experiences, s.m.expBookings = map[string]model.SupplierTerms{}, map[string]model.Experience{}, map[string]model.ExperienceBooking{}
	}
}

func (s *memExperiences) PutTerms(_ context.Context, t *model.SupplierTerms) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	s.m.supplierTerms[t.TenantID+"/"+t.PartnerID] = *t
	return nil
}

func (s *memExperiences) Terms(_ context.Context, tenantID, partnerID string) (*model.SupplierTerms, error) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	t, ok := s.m.supplierTerms[tenantID+"/"+partnerID]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	return &t, nil
}

func (s *memExperiences) ListTerms(_ context.Context, tenantID string) ([]model.SupplierTerms, error) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	out := []model.SupplierTerms{}
	for _, t := range s.m.supplierTerms {
		if t.TenantID == tenantID {
			out = append(out, t)
		}
	}
	return out, nil
}

func (s *memExperiences) Put(_ context.Context, e *model.Experience) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	cp := *e
	cp.Weekdays, cp.StartTimes, cp.AddonFor = append([]int(nil), e.Weekdays...), append([]string(nil), e.StartTimes...), append([]string(nil), e.AddonFor...)
	s.m.experiences[e.TenantID+"/"+e.ID] = cp
	return nil
}

func (s *memExperiences) Get(_ context.Context, tenantID, id string) (*model.Experience, error) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	e, ok := s.m.experiences[tenantID+"/"+id]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	return &e, nil
}

func (s *memExperiences) List(_ context.Context, tenantID string) ([]model.Experience, error) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	out := []model.Experience{}
	for _, e := range s.m.experiences {
		if e.TenantID == tenantID {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *memExperiences) AddBooking(_ context.Context, b *model.ExperienceBooking, capacity int) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	taken := 0
	for _, x := range s.m.expBookings {
		if x.TenantID == b.TenantID && x.ExperienceID == b.ExperienceID && x.SlotAt.Equal(b.SlotAt) && x.Status == model.ExperienceBooked {
			taken += x.Guests
		}
	}
	if taken+b.Guests > capacity {
		return httpx.ErrConflict
	}
	s.m.expBookings[b.TenantID+"/"+b.ID] = *b
	return nil
}

func (s *memExperiences) UpdateBooking(_ context.Context, b *model.ExperienceBooking) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	if _, ok := s.m.expBookings[b.TenantID+"/"+b.ID]; !ok {
		return httpx.ErrNotFound
	}
	s.m.expBookings[b.TenantID+"/"+b.ID] = *b
	return nil
}

func (s *memExperiences) GetBooking(_ context.Context, tenantID, id string) (*model.ExperienceBooking, error) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	b, ok := s.m.expBookings[tenantID+"/"+id]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	return &b, nil
}

func (s *memExperiences) filter(tenantID string, keep func(model.ExperienceBooking) bool) []model.ExperienceBooking {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.init()
	out := []model.ExperienceBooking{}
	for _, b := range s.m.expBookings {
		if b.TenantID == tenantID && keep(b) {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SlotAt.Before(out[j].SlotAt) })
	return out
}

func (s *memExperiences) ForBooking(_ context.Context, tenantID, bookingID string) ([]model.ExperienceBooking, error) {
	return s.filter(tenantID, func(b model.ExperienceBooking) bool { return b.BookingID == bookingID }), nil
}

func (s *memExperiences) Taken(_ context.Context, tenantID, experienceID string, from, to time.Time) (map[int64]int, error) {
	out := map[int64]int{}
	for _, b := range s.filter(tenantID, func(b model.ExperienceBooking) bool {
		return b.ExperienceID == experienceID && b.Status == model.ExperienceBooked && !b.SlotAt.Before(from) && b.SlotAt.Before(to)
	}) {
		out[b.SlotAt.Unix()] += b.Guests
	}
	return out, nil
}

func (s *memExperiences) Between(_ context.Context, tenantID string, from, to time.Time) ([]model.ExperienceBooking, error) {
	return s.filter(tenantID, func(b model.ExperienceBooking) bool { return !b.SlotAt.Before(from) && b.SlotAt.Before(to) }), nil
}

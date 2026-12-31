package store

import (
	"context"
	"sort"

	"concierge-engine/services/core-api/internal/httpx"

	"concierge-engine/services/core-api/internal/model"
)

// Batch reads for list views; see postgres_batch.go.

func idSet(ids []string) map[string]bool {
	m := make(map[string]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func (s *memQuotes) ForRequests(_ context.Context, tenantID string, requestIDs []string) ([]model.Quote, error) {
	want := idSet(requestIDs)
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.Quote{}
	for _, q := range s.m.quotes {
		if q.TenantID == tenantID && want[q.RequestID] {
			out = append(out, *q)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].RequestID != out[j].RequestID {
			return out[i].RequestID < out[j].RequestID
		}
		return out[i].Version < out[j].Version
	})
	return out, nil
}

func (s *memBookings) ForRequests(_ context.Context, tenantID string, requestIDs []string) ([]model.Booking, error) {
	want := idSet(requestIDs)
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.Booking{}
	for _, b := range s.m.bookings {
		if b.TenantID == tenantID && want[b.RequestID] {
			out = append(out, *b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *memDispatch) AssignmentsForBookings(_ context.Context, tenantID string, bookingIDs []string) ([]model.Assignment, error) {
	want := idSet(bookingIDs)
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.Assignment{}
	for _, a := range s.m.assignments {
		if a.TenantID == tenantID && want[a.BookingID] {
			out = append(out, *a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *memDispatch) SetFleetPlate(_ context.Context, tenantID, id, plate string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	f, ok := s.m.fleet[tenantID+"/"+id]
	if !ok {
		return httpx.ErrNotFound
	}
	f.Plate = plate
	return nil
}

func (s *memDispatch) SetCrewPhone(_ context.Context, tenantID, id, phone string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	c, ok := s.m.crew[tenantID+"/"+id]
	if !ok {
		return httpx.ErrNotFound
	}
	c.Phone = phone
	return nil
}

func (s *memDispatch) SetFleetDetails(_ context.Context, tenantID, id string, capacity int, features []string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	f, ok := s.m.fleet[tenantID+"/"+id]
	if !ok {
		return httpx.ErrNotFound
	}
	f.Capacity, f.Features = capacity, append([]string(nil), features...)
	return nil
}

func (s *memDispatch) SetCrewDetails(_ context.Context, tenantID, id, email string, vehicleIDs []string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	c, ok := s.m.crew[tenantID+"/"+id]
	if !ok {
		return httpx.ErrNotFound
	}
	c.Email, c.VehicleIDs = email, append([]string(nil), vehicleIDs...)
	return nil
}

func (s *memDispatch) SetCrewPhoto(_ context.Context, tenantID, id, photoURL string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	c, ok := s.m.crew[tenantID+"/"+id]
	if !ok {
		return httpx.ErrNotFound
	}
	c.PhotoURL = photoURL
	return nil
}

func (s *memDispatch) SetCrewVetted(_ context.Context, tenantID, id string, vetted bool) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	c, ok := s.m.crew[tenantID+"/"+id]
	if !ok {
		return httpx.ErrNotFound
	}
	c.Vetted = vetted
	return nil
}

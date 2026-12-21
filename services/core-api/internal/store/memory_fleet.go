package store

import (
	"context"
	"sort"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) Fleet() FleetStore { return &memFleet{m} }

type memFleet struct{ m *memory }

func (s *memFleet) AddRecord(_ context.Context, r *model.FleetRecord) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	cp := *r
	s.m.fleetRecords[r.TenantID+"/"+r.ID] = &cp
	return nil
}

func (s *memFleet) Records(_ context.Context, tenantID, subjectKind, subjectID string) ([]model.FleetRecord, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.FleetRecord{}
	for _, r := range s.m.fleetRecords {
		if r.TenantID == tenantID && (subjectKind == "" || r.SubjectKind == subjectKind) && (subjectID == "" || r.SubjectID == subjectID) {
			out = append(out, *r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *memFleet) GetRecord(_ context.Context, tenantID, id string) (*model.FleetRecord, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	r, ok := s.m.fleetRecords[tenantID+"/"+id]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	cp := *r
	return &cp, nil
}

func (s *memFleet) DeleteRecord(_ context.Context, tenantID, id string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if _, ok := s.m.fleetRecords[tenantID+"/"+id]; !ok {
		return httpx.ErrNotFound
	}
	delete(s.m.fleetRecords, tenantID+"/"+id)
	return nil
}

func (s *memFleet) AddShift(_ context.Context, sh *model.Shift) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	cp := *sh
	s.m.shifts[sh.TenantID+"/"+sh.ID] = &cp
	return nil
}

func (s *memFleet) Shifts(_ context.Context, tenantID, crewID string, from, to time.Time) ([]model.Shift, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.Shift{}
	for _, sh := range s.m.shifts {
		if sh.TenantID != tenantID || (crewID != "" && sh.CrewID != crewID) {
			continue
		}
		if (!from.IsZero() && !sh.EndAt.After(from)) || (!to.IsZero() && !sh.StartAt.Before(to)) {
			continue
		}
		out = append(out, *sh)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartAt.Before(out[j].StartAt) })
	return out, nil
}

func (s *memFleet) DeleteShift(_ context.Context, tenantID, id string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if _, ok := s.m.shifts[tenantID+"/"+id]; !ok {
		return httpx.ErrNotFound
	}
	delete(s.m.shifts, tenantID+"/"+id)
	return nil
}

func (s *memFleet) AddLog(_ context.Context, e *model.TripLogEntry) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.m.tripLog = append(s.m.tripLog, *e)
	return nil
}

func (s *memFleet) Log(_ context.Context, tenantID string, assignmentIDs []string) ([]model.TripLogEntry, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	want := map[string]bool{}
	for _, id := range assignmentIDs {
		want[id] = true
	}
	out := []model.TripLogEntry{}
	for _, e := range s.m.tripLog {
		if e.TenantID == tenantID && (assignmentIDs == nil || want[e.AssignmentID]) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, nil
}

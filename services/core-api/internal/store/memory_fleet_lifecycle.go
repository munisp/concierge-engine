package store

import (
	"context"
	"fmt"

	"concierge-engine/services/core-api/internal/httpx"
)

// ErrHasTrips: a car or chauffeur with trips on record is kept for the history; switch it off instead.
var ErrHasTrips = fmt.Errorf("%w: it has trips on record, so it stays for the history; switch it off instead", httpx.ErrConflict)

// Switch a car or chauffeur on/off, or remove one that never had a trip (2026-12-31).

func (s *memDispatch) SetFleetActive(_ context.Context, tenantID, id string, active bool) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	f, ok := s.m.fleet[tenantID+"/"+id]
	if !ok {
		return httpx.ErrNotFound
	}
	f.Active = active
	return nil
}

func (s *memDispatch) SetCrewActive(_ context.Context, tenantID, id string, active bool) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	c, ok := s.m.crew[tenantID+"/"+id]
	if !ok {
		return httpx.ErrNotFound
	}
	c.Active = active
	return nil
}

func (s *memDispatch) DeleteFleetResource(_ context.Context, tenantID, id string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if _, ok := s.m.fleet[tenantID+"/"+id]; !ok {
		return httpx.ErrNotFound
	}
	for _, a := range s.m.assignments {
		if a.TenantID == tenantID && a.FleetResourceID == id {
			return ErrHasTrips
		}
	}
	delete(s.m.fleet, tenantID+"/"+id)
	for k, r := range s.m.fleetRecords {
		if r.TenantID == tenantID && r.SubjectKind == "vehicle" && r.SubjectID == id {
			delete(s.m.fleetRecords, k)
		}
	}
	for _, c := range s.m.crew {
		if c.TenantID != tenantID {
			continue
		}
		keep := c.VehicleIDs[:0]
		for _, v := range c.VehicleIDs {
			if v != id {
				keep = append(keep, v)
			}
		}
		c.VehicleIDs = keep
	}
	return nil
}

func (s *memDispatch) DeleteCrewMember(_ context.Context, tenantID, id string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if _, ok := s.m.crew[tenantID+"/"+id]; !ok {
		return httpx.ErrNotFound
	}
	for _, a := range s.m.assignments {
		if a.TenantID == tenantID && a.CrewMemberID == id {
			return ErrHasTrips
		}
	}
	delete(s.m.crew, tenantID+"/"+id)
	for k, r := range s.m.fleetRecords {
		if r.TenantID == tenantID && r.SubjectKind == "chauffeur" && r.SubjectID == id {
			delete(s.m.fleetRecords, k)
		}
	}
	for k, sh := range s.m.shifts {
		if sh.TenantID == tenantID && sh.CrewID == id {
			delete(s.m.shifts, k)
		}
	}
	for k, l := range s.m.chauffLinks {
		if l.TenantID == tenantID && l.CrewMemberID == id {
			delete(s.m.chauffLinks, k)
		}
	}
	return nil
}

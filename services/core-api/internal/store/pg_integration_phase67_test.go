//go:build pg

package store

// Postgres integration — DDPortugal fleet release: records, shifts, trip log, with RLS.

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func TestPGFleet(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tid := pgTenant(t, s, "pg-fleet")
	other := pgTenant(t, s, "pg-fleet-other")
	now := time.Now().UTC().Truncate(time.Second)
	car := newTestUUID()
	r := &model.FleetRecord{ID: newTestUUID(), TenantID: tid, SubjectKind: "vehicle", SubjectID: car, Kind: "insurance",
		Reference: "AP-1", ExpiresAt: now.AddDate(0, 1, 0), CreatedAt: now}
	if err := s.Fleet().AddRecord(ctx, r); err != nil {
		t.Fatal(err)
	}
	d := &model.FleetRecord{ID: newTestUUID(), TenantID: tid, SubjectKind: "vehicle", SubjectID: car, Kind: "repair",
		Downtime: true, StartAt: now, EndAt: now.Add(24 * time.Hour), CostMinor: 45000, Currency: "EUR", CreatedAt: now.Add(time.Second)}
	if err := s.Fleet().AddRecord(ctx, d); err != nil {
		t.Fatal(err)
	}
	list, err := s.Fleet().Records(ctx, tid, "vehicle", car)
	if err != nil || len(list) != 2 || !list[0].ExpiresAt.Equal(r.ExpiresAt) || !list[0].StartAt.IsZero() || !list[1].Downtime || list[1].CostMinor != 45000 {
		t.Fatalf("records: %+v %v", list, err)
	}
	if l, _ := s.Fleet().Records(ctx, other, "", ""); len(l) != 0 {
		t.Fatal("another business sees the records")
	}
	if _, err := s.Fleet().GetRecord(ctx, other, r.ID); err != httpx.ErrNotFound {
		t.Fatalf("other get: %v", err)
	}
	if err := s.Fleet().DeleteRecord(ctx, tid, r.ID); err != nil {
		t.Fatal(err)
	}

	crew := newTestUUID()
	for i := 0; i < 3; i++ {
		sh := &model.Shift{ID: newTestUUID(), TenantID: tid, CrewID: crew, Kind: "shift", StartAt: now.AddDate(0, 0, 7*i), EndAt: now.AddDate(0, 0, 7*i).Add(8 * time.Hour), CreatedAt: now}
		if err := s.Fleet().AddShift(ctx, sh); err != nil {
			t.Fatal(err)
		}
	}
	if sh, _ := s.Fleet().Shifts(ctx, tid, crew, now.AddDate(0, 0, 6), time.Time{}); len(sh) != 2 {
		t.Fatalf("window from: %d", len(sh))
	}
	if sh, _ := s.Fleet().Shifts(ctx, tid, "", time.Time{}, time.Time{}); len(sh) != 3 {
		t.Fatalf("all: %d", len(sh))
	}
	if sh, _ := s.Fleet().Shifts(ctx, other, "", time.Time{}, time.Time{}); len(sh) != 0 {
		t.Fatal("another business sees the shifts")
	}

	a1, a2 := newTestUUID(), newTestUUID()
	for _, e := range []*model.TripLogEntry{{AssignmentID: a1, Kind: "status", Value: "ARRIVED"}, {AssignmentID: a2, Kind: "exception", Value: "traffic", Note: "IC19"}} {
		e.ID, e.TenantID, e.At = newTestUUID(), tid, now
		if err := s.Fleet().AddLog(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if l, _ := s.Fleet().Log(ctx, tid, []string{a2}); len(l) != 1 || l[0].Note != "IC19" {
		t.Fatalf("log for a2: %+v", l)
	}
	if l, _ := s.Fleet().Log(ctx, tid, nil); len(l) != 2 {
		t.Fatalf("whole log: %d", len(l))
	}
	if l, _ := s.Fleet().Log(ctx, tid, []string{}); len(l) != 0 {
		t.Fatal("empty list should match nothing")
	}
}

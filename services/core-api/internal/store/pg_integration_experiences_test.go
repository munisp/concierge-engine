//go:build pg

package store

// DDPortugal CON-01..04 (2026-12-30): supplier terms, experiences and places booked, with RLS and the
// last-place lock.

import (
	"context"
	"sync"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestPGExperiences(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tenant := pgTenant(t, s, "pg-exp")
	other := pgTenant(t, s, "pg-exp-b")
	now := time.Now().UTC().Truncate(time.Second)
	sup := newTestUUID()
	if err := s.Experiences().PutTerms(ctx, &model.SupplierTerms{TenantID: tenant, PartnerID: sup, CommissionPct: 20, PaymentDays: 30, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if tm, err := s.Experiences().Terms(ctx, tenant, sup); err != nil || tm.PaymentDays != 30 {
		t.Fatalf("terms: %+v %v", tm, err)
	}
	if _, err := s.Experiences().Terms(ctx, other, sup); err == nil {
		t.Fatal("another business sees the terms")
	}
	e := &model.Experience{ID: newTestUUID(), TenantID: tenant, SupplierID: sup, Name: "Boat trip", PriceMinor: 5000, Currency: "EUR",
		StartTimes: []string{"10:00"}, Capacity: 2, Active: true, CreatedAt: now}
	if err := s.Experiences().Put(ctx, e); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.Experiences().List(ctx, tenant); len(l) != 1 || l[0].Name != "Boat trip" {
		t.Fatalf("list: %+v", l)
	}
	if l, _ := s.Experiences().List(ctx, other); len(l) != 0 {
		t.Fatal("another business sees the experience")
	}
	slot := now.Add(72 * time.Hour)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := &model.ExperienceBooking{ID: newTestUUID(), TenantID: tenant, ExperienceID: e.ID, BookingID: newTestUUID(), SlotAt: slot, Guests: 1,
				Status: model.ExperienceBooked, Currency: "EUR", CreatedAt: now}
			if s.Experiences().AddBooking(ctx, b, e.Capacity) == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 2 {
		t.Fatalf("capacity 2, %d bookings accepted", ok)
	}
	taken, err := s.Experiences().Taken(ctx, tenant, e.ID, slot.Add(-time.Hour), slot.Add(time.Hour))
	if err != nil || taken[slot.Unix()] != 2 {
		t.Fatalf("taken: %+v %v", taken, err)
	}
	all, _ := s.Experiences().Between(ctx, tenant, slot.Add(-time.Hour), slot.Add(time.Hour))
	if len(all) != 2 {
		t.Fatalf("between: %d", len(all))
	}
	all[0].Status = model.ExperienceCancelled
	if err := s.Experiences().UpdateBooking(ctx, &all[0]); err != nil {
		t.Fatal(err)
	}
	taken, _ = s.Experiences().Taken(ctx, tenant, e.ID, slot.Add(-time.Hour), slot.Add(time.Hour))
	if taken[slot.Unix()] != 1 {
		t.Fatalf("cancelled place still taken: %+v", taken)
	}
	if fb, _ := s.Experiences().ForBooking(ctx, tenant, all[1].BookingID); len(fb) != 1 {
		t.Fatalf("for booking: %+v", fb)
	}
}

//go:build pg

package store

// DDPortugal FLT-01/02 (2026-12-30): vehicle seats and features, chauffeur e-mail and permitted vehicles,
// against real Postgres with RLS.

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestPGFleetDetails(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tenant := pgTenant(t, s, "pg-fleetd")
	other := pgTenant(t, s, "pg-fleetd-b")
	car := &model.FleetResource{ID: newTestUUID(), TenantID: tenant, Kind: "sedan", Label: "E-Class", Active: true, QualityScore: 1}
	crew := &model.CrewMember{ID: newTestUUID(), TenantID: tenant, FullName: "Rui", Active: true, QualityScore: 1}
	if err := s.Dispatch().AddFleetResource(ctx, car); err != nil {
		t.Fatal(err)
	}
	if err := s.Dispatch().AddCrewMember(ctx, crew); err != nil {
		t.Fatal(err)
	}
	if err := s.Dispatch().SetFleetDetails(ctx, tenant, car.ID, 3, []string{"wifi", "child seat"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Dispatch().SetCrewDetails(ctx, tenant, crew.ID, "rui@ddp.example", []string{car.ID}); err != nil {
		t.Fatal(err)
	}
	if err := s.Dispatch().SetFleetDetails(ctx, other, car.ID, 9, nil); err == nil {
		t.Fatal("another business changed the vehicle")
	}
	if err := s.Dispatch().SetCrewDetails(ctx, other, crew.ID, "x@y.example", nil); err == nil {
		t.Fatal("another business changed the chauffeur")
	}
	fl, err := s.Dispatch().ListFleet(ctx, tenant)
	if err != nil || len(fl) != 1 || fl[0].Capacity != 3 || len(fl[0].Features) != 2 {
		t.Fatalf("fleet: %+v %v", fl, err)
	}
	cr, err := s.Dispatch().ListCrew(ctx, tenant)
	if err != nil || len(cr) != 1 || cr[0].Email != "rui@ddp.example" || len(cr[0].VehicleIDs) != 1 || cr[0].VehicleIDs[0] != car.ID {
		t.Fatalf("crew: %+v %v", cr, err)
	}
	if err := s.Dispatch().SetCrewDetails(ctx, tenant, crew.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if cr, _ := s.Dispatch().ListCrew(ctx, tenant); cr[0].Email != "" || len(cr[0].VehicleIDs) != 0 {
		t.Fatalf("cleared: %+v", cr[0])
	}
	// DSP-02: the job e-mail is recorded like the guest e-mails.
	n := &model.BookingNotice{TenantID: tenant, BookingID: newTestUUID(), Key: "job:" + newTestUUID(), Kind: model.NoticeJob, Lang: "en",
		Recipients: []string{"rui@ddp.example"}, Status: "sent", Subject: "New job", SentAt: time.Now().UTC()}
	if err := s.Notices().Record(ctx, n); err != nil {
		t.Fatalf("job notice not recorded: %v", err)
	}
}

//go:build pg

package store

import (
	"context"
	"errors"
	"testing"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// Migration 0057: crew vetting. New crew start unvetted, the flag round-trips through list reads, and row-level
// security keeps one tenant from vetting another tenant's chauffeur.
func TestPGCrewVetting(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tenant := pgTenant(t, s, "pg-crew-vetting")
	other := pgTenant(t, s, "pg-crew-vetting-other")
	c := &model.CrewMember{ID: newTestUUID(), TenantID: tenant, FullName: "PG Vetting Driver", QualityScore: 1, Active: true}
	if err := s.Dispatch().AddCrewMember(ctx, c); err != nil {
		t.Fatal(err)
	}
	vetted := func() bool {
		t.Helper()
		list, err := s.Dispatch().ListCrew(ctx, tenant)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range list {
			if x.ID == c.ID {
				return x.Vetted
			}
		}
		t.Fatal("crew member missing from list")
		return false
	}
	if vetted() {
		t.Fatal("new crew must start unvetted")
	}
	if err := s.Dispatch().SetCrewVetted(ctx, tenant, c.ID, true); err != nil {
		t.Fatal(err)
	}
	if !vetted() {
		t.Fatal("vetting not saved")
	}
	if err := s.Dispatch().SetCrewVetted(ctx, other, c.ID, false); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant: want not found, got %v", err)
	}
	if !vetted() {
		t.Fatal("another tenant changed the vetting")
	}
	if err := s.Dispatch().SetCrewVetted(ctx, tenant, newTestUUID(), true); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unknown id: want not found, got %v", err)
	}
	if err := s.Dispatch().SetCrewVetted(ctx, tenant, c.ID, false); err != nil || vetted() {
		t.Fatalf("unvet: %v", err)
	}
}

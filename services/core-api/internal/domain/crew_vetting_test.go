package domain

// 2026-12-15: everyone is vetted, partners and drivers alike. A new
// chauffeur starts unvetted whatever the caller sends, cannot be assigned
// or suggested until staff mark them vetted, and a partner that is not
// VETTED cannot take a ride.

import (
	"context"
	"errors"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func TestCrewVetting(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	clientID := outreachClient(t, s, tenantID, "+351910000315", false)

	c, err := s.Dispatch.AddCrewMember(ctx, &model.CrewMember{TenantID: tenantID, FullName: "Rui Matos", Vetted: true})
	if err != nil {
		t.Fatal(err)
	}
	if c.Vetted {
		t.Fatal("create must ignore vetted:true; vetting is its own step")
	}

	bookingID := bookAt(t, s, tenantID, clientID, "vet-1", time.Now().Add(48*time.Hour).Unix(), 1)

	// Not suggested while unvetted.
	sug, err := s.Dispatch.SuggestCrew(ctx, tenantID, bookingID)
	if err != nil {
		t.Fatal(err)
	}
	for _, sc := range sug {
		if sc.Crew.ID == c.ID {
			t.Fatal("unvetted chauffeur must not be suggested")
		}
	}

	// Not assignable while unvetted.
	if _, err := s.Dispatch.Assign(ctx, &model.Assignment{TenantID: tenantID, BookingID: bookingID, CrewMemberID: c.ID}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("unvetted assign: want conflict, got %v", err)
	}

	// Vet, then it works and is suggested.
	if c, err = s.Dispatch.SetCrewVetted(ctx, tenantID, c.ID, true); err != nil || !c.Vetted {
		t.Fatalf("vet: %v %+v", err, c)
	}
	if got := outboxHas(t, s, "crew.vetted"); got != 1 {
		t.Fatalf("crew.vetted events: %d", got)
	}
	sug, _ = s.Dispatch.SuggestCrew(ctx, tenantID, bookingID)
	found := false
	for _, sc := range sug {
		found = found || sc.Crew.ID == c.ID
	}
	if !found {
		t.Fatal("vetted chauffeur should be suggested")
	}
	if _, err := s.Dispatch.Assign(ctx, &model.Assignment{TenantID: tenantID, BookingID: bookingID, CrewMemberID: c.ID}); err != nil {
		t.Fatalf("vetted assign: %v", err)
	}

	// Removing vetting blocks the next ride.
	if _, err := s.Dispatch.SetCrewVetted(ctx, tenantID, c.ID, false); err != nil {
		t.Fatal(err)
	}
	b2 := bookAt(t, s, tenantID, clientID, "vet-2", time.Now().Add(96*time.Hour).Unix(), 1)
	if _, err := s.Dispatch.Assign(ctx, &model.Assignment{TenantID: tenantID, BookingID: b2, CrewMemberID: c.ID}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("unvetted again: want conflict, got %v", err)
	}

	// Unknown chauffeur → not found.
	if _, err := s.Dispatch.SetCrewVetted(ctx, tenantID, NewID(), true); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unknown crew: want not found, got %v", err)
	}
	// Another tenant cannot vet this chauffeur.
	other := seedTenantOptIn(t, s, "vet-other", false)
	if _, err := s.Dispatch.SetCrewVetted(ctx, other, c.ID, true); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant vet: want not found, got %v", err)
	}

	// A PENDING partner cannot take a ride; once VETTED it can.
	p, err := s.Partners.Create(ctx, &model.Partner{TenantID: tenantID, Name: "Pending Cars", PayoutRail: "MANUAL"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch.Assign(ctx, &model.Assignment{TenantID: tenantID, BookingID: b2, PartnerID: p.ID}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("pending partner: want conflict, got %v", err)
	}
	if _, err := s.Partners.SetStatus(ctx, tenantID, p.ID, "VETTED"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch.Assign(ctx, &model.Assignment{TenantID: tenantID, BookingID: b2, PartnerID: p.ID}); err != nil {
		t.Fatalf("vetted partner: %v", err)
	}
}

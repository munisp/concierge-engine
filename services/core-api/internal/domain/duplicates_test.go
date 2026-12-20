package domain

// DDPortugal CHN-04: the same guest booked twice for about the same time is flagged, never refused.

import (
	"context"
	"testing"

	"concierge-engine/services/core-api/internal/model"
)

func TestDuplicateBookingWarning(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	rr, _ := s.Clients.Resolve(ctx, tenantID, "+351915556666", "", "Twice Booked")
	at := s.Now().Add(48 * 3600e9).Unix()
	mk := func(key, place string, pickup int64) *model.ServiceRequest {
		t.Helper()
		r, err := s.Booking.CreateRequest(ctx, &model.ServiceRequest{TenantID: tenantID, ClientID: rr.Client.ID,
			IdempotencyKey: key, Items: []model.ServiceItem{{Vertical: "CHAUFFEUR_POINT_TO_POINT",
				PickupAddress: place, DropoffAddress: "Lisbon Airport", PickupAt: pickup, Passengers: 2}}})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := mk("d-1", "Hotel Avenida Palace, Lisboa", at)
	if len(first.PossibleDuplicateOf) != 0 {
		t.Fatalf("first booking flagged: %+v", first.PossibleDuplicateOf)
	}
	// Same guest, same place (written differently), 45 min later → flagged, still created.
	second := mk("d-2", "  hotel avenida palace,  LISBOA ", at+45*60)
	if len(second.PossibleDuplicateOf) != 1 || second.PossibleDuplicateOf[0] != first.ID {
		t.Fatalf("second not flagged: %+v", second.PossibleDuplicateOf)
	}
	// Another place at the same time, and the same place next day → not flagged.
	if r := mk("d-3", "Pestana Palace", at); len(r.PossibleDuplicateOf) != 0 {
		t.Fatalf("different place flagged: %+v", r.PossibleDuplicateOf)
	}
	if r := mk("d-4", "Hotel Avenida Palace, Lisboa", at+24*3600); len(r.PossibleDuplicateOf) != 0 {
		t.Fatalf("next day flagged: %+v", r.PossibleDuplicateOf)
	}
	pairs, err := s.Booking.Duplicates(ctx, tenantID)
	if err != nil || len(pairs) != 1 || pairs[0].RequestA != first.ID || pairs[0].RequestB != second.ID {
		t.Fatalf("pairs: %+v %v", pairs, err)
	}
	// Cancelling one clears the pair; switching the check off clears everything.
	if _, err := s.Booking.Transition(ctx, tenantID, second.ID, model.StateCancelled); err != nil {
		t.Fatal(err)
	}
	if pairs, _ = s.Booking.Duplicates(ctx, tenantID); len(pairs) != 0 {
		t.Fatalf("cancelled pair still listed: %+v", pairs)
	}
	ten, _ := s.Store.Tenants().Get(ctx, tenantID)
	ten.DispatchConfig.DuplicateCheckOff = true
	if _, err := s.Tenants.UpdateConfig(ctx, ten); err != nil {
		t.Fatal(err)
	}
	if r := mk("d-5", "Hotel Avenida Palace, Lisboa", at); len(r.PossibleDuplicateOf) != 0 {
		t.Fatalf("check off but flagged: %+v", r.PossibleDuplicateOf)
	}
}

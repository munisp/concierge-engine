package domain

import (
	"context"
	"errors"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// The confirmation e-mail carries one booking-level link: before dispatch it
// shows the booking, after dispatch the same link follows the trip.
func TestBookingTrackLink(t *testing.T) {
	s := testServices(t, Deps{TripSecret: "test-secret"})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	rr, _ := s.Clients.Resolve(ctx, tenantID, "+31611114444", "", "Link Client")
	sr, err := s.Booking.CreateRequest(ctx, &model.ServiceRequest{
		TenantID: tenantID, ClientID: rr.Client.ID, IdempotencyKey: "btrack-" + NewID()[:8],
		Items: []model.ServiceItem{{
			Vertical: "CHAUFFEUR_POINT_TO_POINT", PickupAddress: "Hotel Avenida",
			DropoffAddress: "Lisbon Airport", PickupAt: s.Now().Add(3 * time.Hour).Unix(),
			Passengers: 1, VehicleClass: "sedan",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	booking := &model.Booking{ID: NewID(), TenantID: tenantID, RequestID: sr.ID,
		State: "CONFIRMED", CreatedAt: s.Now()}
	if err := s.Store.Bookings().Create(ctx, booking); err != nil {
		t.Fatal(err)
	}
	token := s.Trips.BookingTrackTokenFor(tenantID, booking.ID)

	view, err := s.Trips.Track(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if view.AssignmentID != "" || view.Status != "CONFIRMED" || view.Pickup != "Hotel Avenida" || view.Dropoff != "Lisbon Airport" {
		t.Fatalf("booking-only view: %+v", view)
	}
	// No assignment yet: the trip-only routes (photos, messages) get a 404.
	if _, _, err := s.Trips.ClientAssignment(ctx, token); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("assignment before dispatch: %v", err)
	}
	// A booking link must never drive a trip.
	if _, _, err := s.Trips.ParseToken(token); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("driver parser accepted a booking link: %v", err)
	}

	fleet := &model.FleetResource{ID: NewID(), TenantID: tenantID, Kind: "sedan", Label: "BMW 7", Active: true}
	if err := s.Store.Dispatch().AddFleetResource(ctx, fleet); err != nil {
		t.Fatal(err)
	}
	crew := &model.CrewMember{ID: NewID(), TenantID: tenantID, FullName: "Pedro Lopes", Active: true, Vetted: true}
	if err := s.Store.Dispatch().AddCrewMember(ctx, crew); err != nil {
		t.Fatal(err)
	}
	a, err := s.Dispatch.Assign(ctx, &model.Assignment{
		TenantID: tenantID, BookingID: booking.ID, PartnerID: vettedPartner(t, s, tenantID, "MANUAL").ID,
		FleetResourceID: fleet.ID, CrewMemberID: crew.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.Trips.Track(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if view.AssignmentID != a.ID || view.DriverName != "Pedro" || view.VehicleLabel != "BMW 7" {
		t.Fatalf("same link after dispatch: %+v", view)
	}
	if _, aid, err := s.Trips.ClientAssignment(ctx, token); err != nil || aid != a.ID {
		t.Fatalf("assignment after dispatch: %q %v", aid, err)
	}
	// Tampered links fail.
	if _, err := s.Trips.Track(ctx, token[:len(token)-2]+"zz"); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("tampered booking link: %v", err)
	}
}

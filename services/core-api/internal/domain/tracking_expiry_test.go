package domain

// DDPortugal TRK-04: the guest's tracking link closes a set time after the trip window ends.

import (
	"context"
	"testing"
	"time"
)

func TestTrackingLinkExpiry(t *testing.T) {
	now := time.Now()
	s := testServices(t, Deps{TripSecret: "test-secret", Now: func() time.Time { return now }})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	rr, _ := s.Clients.Resolve(ctx, tenantID, "+351911112222", "", "Expiry Client")
	assignmentID := trackFixture(t, s, tenantID, rr.Client.ID)
	token := s.Trips.ClientTokenFor(tenantID, assignmentID)

	view, err := s.Trips.Track(ctx, token)
	if err != nil || view.Expired || view.ExpiresAt.IsZero() || view.Pickup == "" {
		t.Fatalf("open link: %+v %v", view, err)
	}
	// Default 48h after the window ends.
	if got := view.ExpiresAt.Sub(view.WindowEnd); got != 48*time.Hour {
		t.Fatalf("default open period: %v", got)
	}
	now = view.ExpiresAt.Add(time.Minute)
	view, err = s.Trips.Track(ctx, token)
	if err != nil || !view.Expired || view.Pickup != "" || view.DriverName != "" || view.Position != nil {
		t.Fatalf("expired link must show nothing: %+v %v", view, err)
	}
	// The business can keep links open longer.
	ten, _ := s.Store.Tenants().Get(ctx, tenantID)
	ten.DispatchConfig.TrackingLinkHours = 24 * 7
	if _, err := s.Tenants.UpdateConfig(ctx, ten); err != nil {
		t.Fatal(err)
	}
	if view, _ = s.Trips.Track(ctx, token); view.Expired {
		t.Fatalf("7-day setting: %+v", view)
	}
	ten.DispatchConfig.TrackingLinkHours = -1
	if _, err := s.Tenants.UpdateConfig(ctx, ten); err == nil {
		t.Fatal("negative hours must be refused")
	}
}

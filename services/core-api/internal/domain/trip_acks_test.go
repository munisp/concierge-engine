package domain

// DDPortugal DSP-07: in-house chauffeurs confirm their jobs; unconfirmed ones are listed, overdue first.

import (
	"context"
	"testing"
	"time"
)

func TestChauffeurAcknowledgement(t *testing.T) {
	now := time.Now()
	s := testServices(t, Deps{TripSecret: "test-secret", Now: func() time.Time { return now }})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	rr, _ := s.Clients.Resolve(ctx, tenantID, "+351913334444", "", "Ack Client")
	id := trackFixture(t, s, tenantID, rr.Client.ID)
	token := s.Trips.TokenFor(tenantID, id)

	v, err := s.Trips.View(ctx, token)
	if err != nil || v.Acknowledged {
		t.Fatalf("new job not yet confirmed: %+v %v", v, err)
	}
	list, _ := s.Dispatch.Unacknowledged(ctx, tenantID)
	if len(list) != 1 || list[0].Overdue {
		t.Fatalf("waiting list: %+v", list)
	}
	now = now.Add(31 * time.Minute)
	if list, _ = s.Dispatch.Unacknowledged(ctx, tenantID); len(list) != 1 || !list[0].Overdue {
		t.Fatalf("overdue after 30 min: %+v", list)
	}
	// The client's tracking link cannot confirm.
	if _, err := s.Trips.Acknowledge(ctx, s.Trips.ClientTokenFor(tenantID, id)); err == nil {
		t.Fatal("track token must not confirm a job")
	}
	a1, err := s.Trips.Acknowledge(ctx, token)
	if err != nil || a1.Via != "button" {
		t.Fatalf("confirm: %+v %v", a1, err)
	}
	a2, _ := s.Trips.Acknowledge(ctx, token)
	if !a2.AcknowledgedAt.Equal(a1.AcknowledgedAt) {
		t.Fatal("second tap must keep the first confirmation")
	}
	if v, _ = s.Trips.View(ctx, token); !v.Acknowledged {
		t.Fatal("view after confirm")
	}
	if list, _ = s.Dispatch.Unacknowledged(ctx, tenantID); len(list) != 0 {
		t.Fatalf("confirmed job still listed: %+v", list)
	}

	// Starting the trip counts as confirming it.
	id2 := trackFixture(t, s, tenantID, rr.Client.ID)
	if err := s.Trips.Advance(ctx, s.Trips.TokenFor(tenantID, id2), "EN_ROUTE_TO_PICKUP"); err != nil {
		t.Fatal(err)
	}
	if a, err := s.Store.TripAcks().Get(ctx, tenantID, id2); err != nil || a.Via != "trip_started" {
		t.Fatalf("auto-confirm on start: %+v %v", a, err)
	}
}

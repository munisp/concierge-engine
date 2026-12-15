//go:build pg

package store

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

// Batch reads and SQL-side soundscape selection added 2026-12-15 (partner Rides list, upkeep). The in-memory
// store can't catch SQL mistakes: an ambiguous column in RetryableDegraded reached dev before this test existed.

func pgRound4Booking(t *testing.T, s Store, tenant, clientID, partnerID string, pickup int64) (reqID, quoteID, bookingID string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	req := &model.ServiceRequest{ID: newTestUUID(), TenantID: tenant, ClientID: clientID,
		State: model.StateNew, Version: 1, IdempotencyKey: "pg-r4-" + newTestUUID(),
		CreatedAt: now, UpdatedAt: now,
		Items: []model.ServiceItem{{ID: newTestUUID(), TenantID: tenant, Vertical: "chauffeur",
			PickupAddress: "Hotel", DropoffAddress: "Airport", PickupAt: pickup, Passengers: 1}}}
	if err := s.Requests().Create(ctx, req); err != nil {
		t.Fatalf("request: %v", err)
	}
	if partnerID != "" {
		req.SourceKind, req.SourcePartnerID = "hotel", partnerID
		if err := s.Requests().Update(ctx, req); err != nil {
			t.Fatalf("source: %v", err)
		}
	}
	for v := 1; v <= 2; v++ { // two quote versions: the batch read must return both
		q := &model.Quote{ID: newTestUUID(), TenantID: tenant, RequestID: req.ID, Version: v, Origin: "INSTANT",
			TotalMinor: int64(10000 * v), Currency: "EUR", ExpiresAt: now.Add(time.Hour), CreatedAt: now}
		if err := s.Quotes().Create(ctx, q); err != nil {
			t.Fatalf("quote: %v", err)
		}
		quoteID = q.ID
	}
	b := &model.Booking{ID: newTestUUID(), TenantID: tenant, RequestID: req.ID, QuoteID: quoteID,
		State: "CONFIRMED", CreatedAt: now}
	if err := s.Bookings().Create(ctx, b); err != nil {
		t.Fatalf("booking: %v", err)
	}
	return req.ID, quoteID, b.ID
}

func TestPGBatchReadsRound4(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tenant := pgTenant(t, s, "pg-round4-batch")
	cl := &model.Client{ID: newTestUUID(), TenantID: tenant, FullName: "Batch Guest", KYCStatus: "none"}
	if err := s.Clients().Upsert(ctx, cl); err != nil {
		t.Fatal(err)
	}
	p := &model.Partner{ID: newTestUUID(), TenantID: tenant, Name: "PG Round4 Hotel", Verticals: []string{"CHAUFFEUR"},
		Status: "VETTED", QualityScore: 5, PayoutRail: "MANUAL", Kind: model.PartnerKindHotel, CreatedAt: time.Now().UTC()}
	if err := s.Partners().Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	pickup := time.Now().Add(48 * time.Hour).Unix()
	r1, _, b1 := pgRound4Booking(t, s, tenant, cl.ID, p.ID, pickup)
	r2, _, b2 := pgRound4Booking(t, s, tenant, cl.ID, p.ID, pickup+3600)
	_, _, other := pgRound4Booking(t, s, tenant, cl.ID, "", pickup) // not in the batch

	list, err := s.Requests().ForSource(ctx, tenant, p.ID, 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("for source: %d %v", len(list), err)
	}
	for _, r := range list {
		if len(r.Items) != 1 || r.Items[0].PickupAddress != "Hotel" || r.Items[0].PickupAt == 0 {
			t.Fatalf("ForSource must carry the items: %+v", r.Items)
		}
	}
	bks, err := s.Bookings().ForRequests(ctx, tenant, []string{r1, r2})
	if err != nil || len(bks) != 2 {
		t.Fatalf("bookings: %d %v", len(bks), err)
	}
	for _, b := range bks {
		if b.ID == other || b.SourcePartnerID != "" && b.SourcePartnerID != p.ID {
			t.Fatalf("unexpected booking %+v", b)
		}
	}
	qs, err := s.Quotes().ForRequests(ctx, tenant, []string{r1, r2})
	if err != nil || len(qs) != 4 {
		t.Fatalf("quotes: want both versions of both requests, got %d %v", len(qs), err)
	}
	if empty, err := s.Quotes().ForRequests(ctx, tenant, nil); err != nil || len(empty) != 0 {
		t.Fatalf("empty batch: %v %v", empty, err)
	}

	fleet := &model.FleetResource{ID: newTestUUID(), TenantID: tenant, Kind: "SEDAN", Label: "PG R4 Car", QualityScore: 1, Active: true}
	if err := s.Dispatch().AddFleetResource(ctx, fleet); err != nil {
		t.Fatal(err)
	}
	start := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	a := &model.Assignment{ID: newTestUUID(), TenantID: tenant, BookingID: b1, FleetResourceID: fleet.ID,
		Status: "ASSIGNED", StartAt: start, EndAt: start.Add(time.Hour), CreatedAt: time.Now().UTC()}
	if err := s.Dispatch().CreateAssignment(ctx, a); err != nil {
		t.Fatal(err)
	}
	as, err := s.Dispatch().AssignmentsForBookings(ctx, tenant, []string{b1, b2})
	if err != nil || len(as) != 1 || as[0].ID != a.ID || !as[0].StartAt.Equal(start) {
		t.Fatalf("assignments: %+v %v", as, err)
	}
}

func TestPGSoundscapeSelectionRound4(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tenant := pgTenant(t, s, "pg-round4-sound")
	cl := &model.Client{ID: newTestUUID(), TenantID: tenant, FullName: "Sound Guest", KYCStatus: "none"}
	if err := s.Clients().Upsert(ctx, cl); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	mk := func(pickup time.Time, status, detail string, made, touched time.Time) string {
		var p int64
		if !pickup.IsZero() {
			p = pickup.Unix()
		}
		_, _, bid := pgRound4Booking(t, s, tenant, cl.ID, "", p)
		sc := &model.Soundscape{ID: newTestUUID(), TenantID: tenant, BookingID: bid, ClientID: cl.ID, Status: status,
			Genre: "lounge", Mood: "chill", TempoBPM: 90, Title: "T", Duration: 180, Detail: detail,
			IdempotencyKey: "soundscape:" + bid, CreatedAt: made, UpdatedAt: touched}
		if err := s.Soundscapes().Create(ctx, sc); err != nil {
			t.Fatalf("soundscape: %v", err)
		}
		return sc.ID
	}
	old := now.Add(-40 * 24 * time.Hour)
	dueRide := mk(now.Add(-4*24*time.Hour), model.SoundscapeRendered, "ref:x", old, old)
	futureRide := mk(now.Add(30*24*time.Hour), model.SoundscapeRendered, "ref:x", old, old)
	undatedOld := mk(time.Time{}, model.SoundscapeRendered, "ref:x", old, old)
	undatedNew := mk(time.Time{}, model.SoundscapeRendered, "ref:x", now, now)

	due, err := s.Soundscapes().DueForAudioRemoval(ctx, tenant, now.Add(-72*time.Hour), now.Add(-30*24*time.Hour), 100)
	if err != nil {
		t.Fatalf("due: %v", err)
	}
	got := map[string]bool{}
	for _, sc := range due {
		got[sc.ID] = true
	}
	if !got[dueRide] || !got[undatedOld] || got[futureRide] || got[undatedNew] || len(due) != 2 {
		t.Fatalf("due for removal: %v (want ride 4 days ago and the 40-day-old undated one)", got)
	}

	idle := now.Add(-time.Hour)
	missLater := mk(now.Add(48*time.Hour), model.SoundscapeDegraded, "provider-error: music provider returned 503", idle, idle)
	missSooner := mk(now.Add(24*time.Hour), model.SoundscapeDegraded, "provider-error: unreachable", idle, idle)
	_ = mk(now.Add(48*time.Hour), model.SoundscapeDegraded, "provider-error: 503", now, now)          // just retried
	_ = mk(now.Add(5*time.Minute), model.SoundscapeDegraded, "provider-error: 503", idle, idle)       // about to start
	_ = mk(now.Add(48*time.Hour), model.SoundscapeDegraded, "provider:not-configured", idle, idle)   // not a provider failure
	_ = mk(now.Add(48*time.Hour), model.SoundscapeDegraded, "render-interrupted", idle, idle)        // handled elsewhere

	retry, err := s.Soundscapes().RetryableDegraded(ctx, tenant, now.Add(15*time.Minute), now.Add(-10*time.Minute), 10)
	if err != nil {
		t.Fatalf("retryable: %v", err)
	}
	if len(retry) != 2 || retry[0].ID != missSooner || retry[1].ID != missLater {
		ids := []string{}
		for _, r := range retry {
			ids = append(ids, r.ID+" "+r.Detail)
		}
		t.Fatalf("retryable: want [sooner, later], got %v", ids)
	}
	if one, err := s.Soundscapes().RetryableDegraded(ctx, tenant, now.Add(15*time.Minute), now.Add(-10*time.Minute), 1); err != nil || len(one) != 1 || one[0].ID != missSooner {
		t.Fatalf("limit 1 must take the soonest pick-up: %+v %v", one, err)
	}
}

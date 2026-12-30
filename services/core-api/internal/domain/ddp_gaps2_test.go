package domain

// DDPortugal gaps wave 2 (2026-12-30): price tester, channel report, guest e-mail follow-ups, dispatcher map.

import (
	"context"
	"strings"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestWave2Reports(t *testing.T) {
	url, _ := fakeMail(t)
	s := testServices(t, Deps{EmailURL: url, SyncNotices: true})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	_, _ = s.Notices.PutSettings(ctx, &model.NoticeSettings{TenantID: tenantID, Enabled: true})
	hotel, _ := s.Partners.Create(ctx, &model.Partner{ID: NewID(), TenantID: tenantID, Name: "Hotel Avenida",
		Verticals: []string{"ground"}, Status: "VETTED", PayoutRail: "MANUAL"})

	// Price tester: same steps as a quote, nothing saved.
	before, _ := s.Store.Requests().Since(ctx, tenantID, time.Now().Add(-time.Hour), 100)
	p, err := s.Booking.TryPrice(ctx, tenantID, PriceTryInput{Vertical: "CHAUFFEUR_POINT_TO_POINT", Pickup: "Hotel Lobby",
		Dropoff: "Airport", KM: 20, Passengers: 2, PickupAt: s.Now().Add(48 * time.Hour).Unix()})
	if err != nil || p.TotalMinor < 9000 || p.Currency != "EUR" {
		t.Fatalf("price try: %+v %v", p, err)
	}
	after, _ := s.Store.Requests().Since(ctx, tenantID, time.Now().Add(-time.Hour), 100)
	if len(after) != len(before) {
		t.Fatal("price tester saved a request")
	}

	// Two hotel bookings for one chauffeur: Lisbon at 10:00, Porto at 12:30 — he cannot make both.
	base := s.Now().Add(48 * time.Hour).Truncate(time.Hour)
	mk := func(key string, at time.Time, lat, lng float64) *model.Booking {
		it := sourceItem63(s)
		it.PickupAt, it.Hours = at.Unix(), 0
		it.PickupLat, it.PickupLng, it.DropoffLat, it.DropoffLng = lat, lng, lat+0.01, lng+0.01
		r, err := s.Channels.CreateSourcedRequest(ctx, tenantID, hotel.ID, &SourcedRequestInput{GuestName: "Guest " + key,
			GuestPhone: "+35191000000" + key[len(key)-1:], Items: []model.ServiceItem{it}, IdempotencyKey: key})
		if err != nil {
			t.Fatal(err)
		}
		q, _, err := s.Booking.QuoteRequest(ctx, tenantID, r.ID)
		if err != nil {
			t.Fatal(err)
		}
		b, err := s.Booking.Confirm(ctx, tenantID, q.ID)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b1 := mk("w2-1", base, 38.7223, -9.1393)
	b2 := mk("w2-2", base.Add(150*time.Minute), 41.1579, -8.6291)
	crew := &model.CrewMember{ID: NewID(), TenantID: tenantID, FullName: "Rui Costa", Active: true, Vetted: true}
	_ = s.Store.Dispatch().AddCrewMember(ctx, crew)
	for i, b := range []*model.Booking{b1, b2} {
		f := &model.FleetResource{ID: NewID(), TenantID: tenantID, Kind: "VEHICLE", Label: "Car " + string(rune('A'+i)), Active: true, QualityScore: 8}
		_ = s.Store.Dispatch().AddFleetResource(ctx, f)
		if _, err := s.Dispatch.Assign(ctx, &model.Assignment{TenantID: tenantID, BookingID: b.ID, FleetResourceID: f.ID, CrewMemberID: crew.ID}); err != nil {
			t.Fatalf("assign %d: %v", i, err)
		}
	}
	m, err := s.Dispatch.Map(ctx, tenantID, base.In(TenantZone(mustTenant(t, s, tenantID), "")).Format("2006-01-02"))
	if err != nil || len(m.Jobs) < 2 {
		t.Fatalf("map: %+v %v", m, err)
	}
	if len(m.Conflicts) != 1 || !strings.Contains(m.Conflicts[0].Message, "Rui Costa") {
		t.Fatalf("expected one travel conflict: %+v", m.Conflicts)
	}

	// Channel report: both came through the hotel channel and were confirmed.
	rep, err := s.ChannelReport(ctx, tenantID, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	conf := 0
	for _, r := range rep.Rows {
		conf += r.Confirmed
	}
	if conf != 2 {
		t.Fatalf("channel report confirmed=%d: %+v", conf, rep.Rows)
	}

	// Nobody on these bookings has an e-mail address: the confirmations need following up.
	fu, err := s.Notices.FollowUps(ctx, tenantID, 7)
	if err != nil || len(fu) < 2 || fu[0].FollowUp == "" {
		t.Fatalf("follow-ups: %+v %v", fu, err)
	}
}

func mustTenant(t *testing.T, s *Services, id string) *model.Tenant {
	t.Helper()
	tn, err := s.Store.Tenants().Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return tn
}

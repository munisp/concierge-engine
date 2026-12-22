package domain

// DDPortugal FLTAPI-03 (flight rules) and INC-01..04 (partner incentives).

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestFlightRules(t *testing.T) {
	now := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	s := testServices(t, Deps{Now: func() time.Time { return now }})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	res, _ := s.Clients.Resolve(ctx, tenantID, "+351913330044", "", "Flight Guest")
	cid := res.Client.ID

	r, _ := s.Journeys.Rules(ctx, tenantID)
	if r.BaseBufferMinutes != 45 || r.MaxBufferMinutes != 90 || !r.NotifyGuest {
		t.Fatalf("defaults: %+v", r)
	}
	bad := *r
	bad.OriginRules = []model.OriginRule{{Label: "UK", Airports: []string{"heathrow"}, ExtraMinutes: 10}}
	if _, err := s.Journeys.PutRules(ctx, &bad); err == nil {
		t.Fatal("bad airport code accepted")
	}
	r.BaseBufferMinutes, r.FlagDelayMinutes, r.MoveEarlier = 30, 30, false
	r.OriginRules = []model.OriginRule{{Label: "Outside Schengen", Airports: []string{"lhr", "JFK"}, ExtraMinutes: 20}}
	if _, err := s.Journeys.PutRules(ctx, r); err != nil {
		t.Fatal(err)
	}
	if got := s.Journeys.bufferFor(ctx, tenantID, cid, "LHR"); got != 50 {
		t.Fatalf("LHR buffer %d, want 30+20", got)
	}
	if got := s.Journeys.bufferFor(ctx, tenantID, cid, "OPO"); got != 30 {
		t.Fatalf("OPO buffer %d", got)
	}

	// Follow a booking's flight: the flight lands pick-up minus the buffer; only once.
	pickup := now.Add(30 * time.Hour).Truncate(time.Minute)
	if _, err := s.Catalog.Add(ctx, &model.CatalogService{TenantID: tenantID, Vertical: "CHAUFFEUR_POINT_TO_POINT", Name: "Sedan|fl",
		BaseMinor: 9000, Currency: "EUR", AutoQuotable: true, Active: true}); err != nil {
		t.Fatal(err)
	}
	sr, err := s.Booking.CreateRequest(ctx, &model.ServiceRequest{TenantID: tenantID, ClientID: cid, IdempotencyKey: "fl-follow",
		Items: []model.ServiceItem{{Vertical: "CHAUFFEUR_POINT_TO_POINT", PickupAddress: "Lisbon Airport", DropoffAddress: "Hotel Avenida",
			PickupAt: pickup.Unix(), Passengers: 2, FlightNumber: "BA500"}}})
	if err != nil {
		t.Fatal(err)
	}
	b := &model.Booking{ID: NewID(), TenantID: tenantID, RequestID: sr.ID, State: "CONFIRMED", CreatedAt: now}
	if err := s.Store.Bookings().Create(ctx, b); err != nil {
		t.Fatal(err)
	}
	fl, err := s.Journeys.FollowBooking(ctx, tenantID, b.ID, "lhr")
	if err != nil || fl == nil || !fl.SchedStart.Equal(pickup.Add(-50*time.Minute)) {
		t.Fatalf("follow: %+v %v", fl, err)
	}
	if again, err := s.Journeys.FollowBooking(ctx, tenantID, b.ID, "LHR"); err != nil || again != nil {
		t.Fatalf("second follow: %+v %v", again, err)
	}
	legs, _ := s.Store.Itineraries().ForBooking(ctx, tenantID, b.ID)
	if len(legs) != 1 || legs[0].LinkedLegID != fl.ID {
		t.Fatalf("ground leg: %+v", legs)
	}
	gl := legs[0]

	// Early landing: the guest is still met at the booked time.
	if _, err := s.Journeys.ApplyFlightUpdate(ctx, tenantID, fl.ID, &model.FlightStatusReport{FlightNumber: "BA500",
		Status: model.LegScheduled, DelayMinutes: -20, Source: "live"}); err != nil {
		t.Fatal(err)
	}
	g, _ := s.Store.Itineraries().Get(ctx, tenantID, gl.ID)
	if !g.ActualStart.IsZero() && g.ActualStart.Before(gl.SchedStart) {
		t.Fatalf("moved earlier: %v < %v", g.ActualStart, gl.SchedStart)
	}

	// 40 minutes late: pick-up = landing + 50, and it needs attention (flag 30).
	if _, err := s.Journeys.ApplyFlightUpdate(ctx, tenantID, fl.ID, &model.FlightStatusReport{FlightNumber: "BA500",
		Status: model.LegDelayed, DelayMinutes: 40, Source: "live"}); err != nil {
		t.Fatal(err)
	}
	g, _ = s.Store.Itineraries().Get(ctx, tenantID, gl.ID)
	if want := fl.SchedEnd.Add(40 * time.Minute).Add(50 * time.Minute); !g.ActualStart.Equal(want) {
		t.Fatalf("delayed pick-up %v want %v", g.ActualStart, want)
	}
	att, err := s.Journeys.Attention(ctx, tenantID)
	if err != nil || len(att) != 1 || att[0].BookingID != b.ID || att[0].DelayMinutes != 40 {
		t.Fatalf("attention: %+v %v", att, err)
	}

	// Cancelled: still listed, now as cancelled.
	if _, err := s.Journeys.ApplyFlightUpdate(ctx, tenantID, fl.ID, &model.FlightStatusReport{FlightNumber: "BA500",
		Status: model.LegCancelled, Source: "live"}); err != nil {
		t.Fatal(err)
	}
	att, _ = s.Journeys.Attention(ctx, tenantID)
	if len(att) != 1 || att[0].Status != model.LegCancelled {
		t.Fatalf("cancelled attention: %+v", att)
	}
}

func TestPartnerIncentives(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := testServices(t, Deps{Now: func() time.Time { return now }})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	hotel := seedPartner56(t, s, tenantID, "Incentive Hotel", 10)
	if _, err := s.Folios.SetBillToDesk(ctx, tenantID, hotel.ID, true); err != nil {
		t.Fatal(err)
	}

	st, _ := s.Incentives.Settings(ctx, tenantID)
	if st.PeriodKind != "month" || len(st.Tiers) != 3 {
		t.Fatalf("defaults: %+v", st)
	}
	dup := *st
	dup.Tiers = []model.GrowthTier{{Key: "a", Label: "A", MinGrowthPct: 10, CreditPct: 1}, {Key: "b", Label: "B", MinGrowthPct: 10, CreditPct: 2}}
	if _, err := s.Incentives.PutSettings(ctx, &dup); err == nil {
		t.Fatal("two tiers at the same growth accepted")
	}

	b := confirmSourced66(t, s, tenantID, hotel.ID, "+351910000088", "inc-1")
	p, _ := s.Profit.ForBooking(ctx, tenantID, b.ID)
	if p.RevenueMinor <= 0 {
		t.Fatalf("revenue: %+v", p)
	}
	// Baseline typed in at 80% of this month's revenue → +25% growth → Silver (2%).
	base := p.RevenueMinor * 4 / 5
	if _, err := s.Incentives.PutTarget(ctx, &model.PartnerTarget{TenantID: tenantID, PartnerID: hotel.ID, Period: "2026-12",
		TargetMinor: p.RevenueMinor * 2, BaselineMinor: &base, Currency: "eur"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Incentives.PutTarget(ctx, &model.PartnerTarget{TenantID: tenantID, PartnerID: hotel.ID, Period: "2026-13", Currency: "EUR"}); err == nil {
		t.Fatal("month 13 accepted")
	}
	rows, err := s.Incentives.Report(ctx, tenantID, "2026-12")
	if err != nil || len(rows) != 1 {
		t.Fatalf("report: %+v %v", rows, err)
	}
	r := rows[0]
	if r.BaselineSource != "typed_in" || r.Tier != "silver" || r.TargetPct != 50 || r.PeriodOver || r.NextTierLabel != "Gold" ||
		r.CreditMinor != round(float64(p.RevenueMinor)*0.02) || r.NextTierGapMinor <= 0 {
		t.Fatalf("row: %+v (revenue %d)", r, p.RevenueMinor)
	}
	if _, err := s.Incentives.Award(ctx, tenantID, hotel.ID, "2026-12", ""); err == nil {
		t.Fatal("awarded before the month ended")
	}

	// January: award; the December statement is still open, so it waits.
	now = time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	a, err := s.Incentives.Award(ctx, tenantID, hotel.ID, "2026-12", "")
	if err != nil || a.Status != "pending" || a.CreditMinor != r.CreditMinor {
		t.Fatalf("award: %+v %v", a, err)
	}
	if _, err := s.Incentives.Award(ctx, tenantID, hotel.ID, "2026-12", ""); err == nil {
		t.Fatal("second award accepted")
	}
	f, err := s.Folios.Issue(ctx, tenantID, hotel.ID, "2026-12", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	before := f.OutstandingMinor()
	a, err = s.Incentives.ApplyAward(ctx, tenantID, a.ID)
	if err != nil || a.Status != "applied" || a.FolioID != f.ID {
		t.Fatalf("apply: %+v %v", a, err)
	}
	for _, x := range folioFor66(t, s, tenantID, hotel.ID) {
		if x.ID == f.ID && x.OutstandingMinor() != before-a.CreditMinor {
			t.Fatalf("outstanding %d, want %d", x.OutstandingMinor(), before-a.CreditMinor)
		}
	}
	if _, err := s.Incentives.ApplyAward(ctx, tenantID, a.ID); err == nil {
		t.Fatal("applied twice")
	}

	// No baseline (last December empty) and none typed in → not eligible.
	if err := s.Incentives.DeleteTarget(ctx, tenantID, hotel.ID, "2026-12"); err != nil {
		t.Fatal(err)
	}
	rows, _ = s.Incentives.Report(ctx, tenantID, "2026-12")
	if len(rows) != 1 || rows[0].Eligible || rows[0].Tier != "" || rows[0].Award == nil {
		t.Fatalf("without baseline: %+v", rows)
	}
}

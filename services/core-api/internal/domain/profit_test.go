package domain

// DDPortugal Release 2: costs, extras, contribution, report and partner desk limits.

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func lineFor(t *testing.T, s *Services, tenantID, partnerID, bookingID string) int64 {
	t.Helper()
	for _, f := range folioFor66(t, s, tenantID, partnerID) {
		for _, l := range f.Lines {
			if l.BookingID == bookingID {
				return l.AmountMinor
			}
		}
	}
	t.Fatal("no statement line")
	return 0
}

func TestProfitability(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	hotel := seedPartner56(t, s, tenantID, "Profit Hotel", 10)
	if _, err := s.Channels.SetPartnerKind(ctx, tenantID, hotel.ID, model.PartnerKindHotel); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Folios.SetBillToDesk(ctx, tenantID, hotel.ID, true); err != nil {
		t.Fatal(err)
	}

	st, err := s.Profit.Settings(ctx, tenantID)
	if err != nil || len(st.CostCategories) == 0 || st.Overhead.Method != "none" {
		t.Fatalf("defaults: %+v %v", st, err)
	}
	bad := *st
	bad.Overhead = model.Overhead{Method: "pct_revenue", Pct: 150}
	if _, err := s.Profit.PutSettings(ctx, &bad); err == nil {
		t.Fatal("150% overhead accepted")
	}
	for i := range st.ExtraRates {
		if st.ExtraRates[i].Key == "waiting" {
			st.ExtraRates[i].UnitMinor, st.ExtraRates[i].FreeUnits = 50, 60 // 0.50 a minute after the first hour
		}
	}
	st.Overhead = model.Overhead{Method: "per_booking", AmountMinor: 500}
	if _, err := s.Profit.PutSettings(ctx, st); err != nil {
		t.Fatal(err)
	}

	b := confirmSourced66(t, s, tenantID, hotel.ID, "+351910000077", "pf-1")
	line0 := lineFor(t, s, tenantID, hotel.ID, b.ID)
	add := func(side, cat string, qty float64, amount int64) (*model.MoneyEntry, error) {
		return s.Profit.AddEntry(ctx, tenantID, b.ID, "qa", model.MoneyEntry{Side: side, Category: cat, Quantity: qty, AmountMinor: amount})
	}
	if _, err := add(model.EntryCost, "fuel", 0, 1200); err != nil {
		t.Fatal(err)
	}
	if _, err := add(model.EntryCost, "tolls", 0, 300); err != nil {
		t.Fatal(err)
	}
	if _, err := add(model.EntryCost, "caviar", 0, 300); err == nil {
		t.Fatal("unknown cost kind accepted")
	}
	if _, err := add(model.EntryExtra, "waiting", 30, 0); err == nil {
		t.Fatal("waiting inside the free hour charged")
	}
	wait, err := add(model.EntryExtra, "waiting", 90, 0)
	if err != nil || wait.AmountMinor != 1500 || !wait.OnStatement {
		t.Fatalf("waiting 90 min: %+v %v", wait, err)
	}
	if got := lineFor(t, s, tenantID, hotel.ID, b.ID); got != line0+1500 {
		t.Fatalf("statement line %d, want %d", got, line0+1500)
	}

	p, err := s.Profit.ForBooking(ctx, tenantID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.ExtrasMinor <= 0 || p.ExtrasMinor > 1500 || p.RevenueMinor != p.FareMinor+p.ExtrasMinor || p.CostsMinor < 1500 ||
		p.ContributionMinor != p.RevenueMinor-p.CostsMinor || p.OverheadMinor != 500 || p.NetMinor != p.ContributionMinor-500 {
		t.Fatalf("profit: %+v", p)
	}
	if p.FareMinor+p.ExtrasMinor+p.VATMinor != line0+1500 {
		t.Fatalf("revenue + VAT %d should equal what is billed %d", p.FareMinor+p.ExtrasMinor+p.VATMinor, line0+1500)
	}

	// The cost kind that no longer counts stays on record but leaves the contribution.
	for i := range st.CostCategories {
		if st.CostCategories[i].Key == "fuel" {
			st.CostCategories[i].Counts = false
		}
	}
	if _, err := s.Profit.PutSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	p2, _ := s.Profit.ForBooking(ctx, tenantID, b.ID)
	if p2.CostsMinor != p.CostsMinor-1200 {
		t.Fatalf("fuel not counting: %d vs %d", p2.CostsMinor, p.CostsMinor)
	}

	if err := s.Profit.DeleteEntry(ctx, tenantID, b.ID, wait.ID); err != nil {
		t.Fatal(err)
	}
	if got := lineFor(t, s, tenantID, hotel.ID, b.ID); got != line0 {
		t.Fatalf("statement line after removing the extra %d, want %d", got, line0)
	}

	now := time.Now().UTC()
	rep, err := s.Profit.Report(ctx, tenantID, "partner", now.AddDate(0, 0, -30), now.AddDate(0, 0, 400-31))
	if err != nil || len(rep.Rows) != 1 || rep.Rows[0].Label != "Profit Hotel" || rep.Rows[0].Bookings != 1 || len(rep.Totals) != 1 {
		t.Fatalf("report: %+v %v", rep, err)
	}
	if _, err := s.Profit.Report(ctx, tenantID, "colour", now.AddDate(0, 0, -1), now); err == nil {
		t.Fatal("unknown grouping accepted")
	}

	// PRT-05 desk limits.
	if _, err := s.Profit.PutDeskLimits(ctx, &model.DeskLimits{TenantID: tenantID, Partners: []model.PartnerLimit{{PartnerID: "nope", MinNoticeHours: 4}}}); err == nil {
		t.Fatal("unknown partner accepted")
	}
	if _, err := s.Profit.PutDeskLimits(ctx, &model.DeskLimits{TenantID: tenantID, DefaultMinNoticeHours: 6,
		Partners: []model.PartnerLimit{{PartnerID: hotel.ID, MinNoticeHours: 48, ServiceIDs: []string{"svc-a"}}}}); err != nil {
		t.Fatal(err)
	}
	if h, allowed := s.Profit.DeskRules(ctx, tenantID, hotel.ID); h != 48 || !allowed["svc-a"] || allowed["svc-b"] {
		t.Fatalf("hotel rules %d %v", h, allowed)
	}
	if h, allowed := s.Profit.DeskRules(ctx, tenantID, "someone-else"); h != 6 || allowed != nil {
		t.Fatalf("default rules %d %v", h, allowed)
	}
}

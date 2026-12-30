package domain

import (
	"context"
	"sync"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestExperiencesAddonsAndReport(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	hotel, _ := s.Partners.Create(ctx, &model.Partner{ID: NewID(), TenantID: tenantID, Name: "Hotel Avenida", Verticals: []string{"ground"}, Status: "VETTED", PayoutRail: "MANUAL"})
	sup, _ := s.Partners.Create(ctx, &model.Partner{ID: NewID(), TenantID: tenantID, Name: "Quinta do Vale Wines", Verticals: []string{"experiences"}, Status: "VETTED", PayoutRail: "MANUAL"})

	// CON-01 terms
	if _, err := s.Experiences.PutTerms(ctx, tenantID, "ops", model.SupplierTerms{PartnerID: sup.ID, CommissionPct: 120}); err == nil {
		t.Fatal("commission over 100% accepted")
	}
	if _, err := s.Experiences.PutTerms(ctx, tenantID, "ops", model.SupplierTerms{PartnerID: sup.ID, CommissionPct: 20, PaymentDays: 30,
		CancellationTerms: "Free until 48 hours before", ContactEmail: "reservas@quinta.example"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.Experiences.Suppliers(ctx, tenantID); len(l) != 1 || l[0].PartnerName != "Quinta do Vale Wines" {
		t.Fatalf("suppliers: %+v", l)
	}

	// CON-02 experience
	base := model.Experience{SupplierID: sup.ID, Name: "Douro wine tasting", PriceMinor: 6000, CostMinor: 4000, StartTimes: []string{"10:00", "15:00"},
		DurationMinutes: 120, Capacity: 3, LeadHours: 24, Active: true}
	bad := base
	bad.StartTimes = []string{"25:00"}
	if _, err := s.Experiences.Save(ctx, tenantID, "ops", bad); err == nil {
		t.Fatal("start time 25:00 accepted")
	}
	e, err := s.Experiences.Save(ctx, tenantID, "ops", base)
	if err != nil || e.Currency != "EUR" {
		t.Fatalf("save: %+v %v", e, err)
	}

	// a confirmed hotel booking two days ahead
	r, err := s.Channels.CreateSourcedRequest(ctx, tenantID, hotel.ID, &SourcedRequestInput{GuestName: "Ana", GuestPhone: "+351910000001",
		Items: []model.ServiceItem{sourceItem63(s)}, IdempotencyKey: "exp-1"})
	if err != nil {
		t.Fatal(err)
	}
	q, _, _ := s.Booking.QuoteRequest(ctx, tenantID, r.ID)
	b, err := s.Booking.Confirm(ctx, tenantID, q.ID)
	if err != nil {
		t.Fatal(err)
	}
	ad, err := s.Experiences.Addons(ctx, tenantID, b.ID)
	if err != nil || len(ad.Offers) != 1 || len(ad.Offers[0].Slots) != 2 {
		t.Fatalf("offers: %+v %v", ad, err)
	}
	slot := ad.Offers[0].Slots[1] // 15:00
	if !slot.Bookable || slot.Left != 3 {
		t.Fatalf("slot: %+v", slot)
	}
	in := AddonInput{ExperienceID: e.ID, SlotAt: slot.At.Unix(), Guests: 2}
	eb, err := s.Experiences.AddToBooking(ctx, tenantID, b.ID, "ops", in)
	if err != nil || eb.PriceMinor != 12000 || eb.CostMinor != 8000 || eb.ExtraEntryID == "" || eb.CostEntryID == "" {
		t.Fatalf("add: %+v %v", eb, err)
	}
	if _, err := s.Experiences.AddToBooking(ctx, tenantID, b.ID, "ops", in); err == nil {
		t.Fatal("over capacity accepted (2 + 2 > 3)")
	}
	p, err := s.Profit.ForBooking(ctx, tenantID, b.ID)
	if err != nil || p.ExtrasMinor <= 0 {
		t.Fatalf("profit has the experience: %+v %v", p, err)
	}

	// Last place: eight people at once, exactly one gets it.
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Experiences.AddToBooking(ctx, tenantID, b.ID, "ops", AddonInput{ExperienceID: e.ID, SlotAt: slot.At.Unix(), Guests: 1}); err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("last place sold %d times", won)
	}

	// CON-03 report, then removing puts the places back.
	rep, err := s.Experiences.Report(ctx, tenantID, time.Now(), time.Now().Add(7*24*time.Hour))
	if err != nil || len(rep.Experiences) != 1 || rep.Experiences[0].Guests != 3 || rep.Experiences[0].MarginMinor != 18000-12000 || rep.Suppliers[0].Label != "Quinta do Vale Wines" {
		t.Fatalf("report: %+v %v", rep, err)
	}
	if _, err := s.Experiences.RemoveFromBooking(ctx, tenantID, b.ID, eb.ID, "ops"); err != nil {
		t.Fatal(err)
	}
	ad, _ = s.Experiences.Addons(ctx, tenantID, b.ID)
	if ad.Offers[0].Slots[1].Left != 2 {
		t.Fatalf("places not given back: %+v", ad.Offers[0].Slots[1])
	}
	p2, _ := s.Profit.ForBooking(ctx, tenantID, b.ID)
	if p2.ExtrasMinor >= p.ExtrasMinor {
		t.Fatalf("removed experience still charged: %d >= %d", p2.ExtrasMinor, p.ExtrasMinor)
	}
}

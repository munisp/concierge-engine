package domain

// DDPortugal BKG-08: cancellation and no-show fees under the business's policy.

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func setCancelPolicy(t *testing.T, s *Services, tenantID string, p *model.CancellationPolicy) {
	t.Helper()
	ten, err := s.Store.Tenants().Get(context.Background(), tenantID)
	if err != nil {
		t.Fatal(err)
	}
	ten.PricingRules.Cancellation = p
	if _, err := s.Tenants.UpdateConfig(context.Background(), ten); err != nil {
		t.Fatal(err)
	}
}

func TestCancellationFees(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID) // Sedan 9000 EUR
	hotel := seedPartner56(t, s, tenantID, "Cancel Hotel", 10)
	if _, err := s.Channels.SetPartnerKind(ctx, tenantID, hotel.ID, model.PartnerKindHotel); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Folios.SetBillToDesk(ctx, tenantID, hotel.ID, true); err != nil {
		t.Fatal(err)
	}

	// No policy: cancelling is free and the statement line goes to 0.
	b0 := confirmSourced66(t, s, tenantID, hotel.ID, "+351910000010", "cx-0")
	if _, err := s.Booking.Transition(ctx, tenantID, b0.RequestID, model.StateCancelled); err != nil {
		t.Fatal(err)
	}
	c0, err := s.Cancellations.Get(ctx, tenantID, b0.ID)
	if err != nil || c0.Kind != model.CancelKindFree || c0.FeeMinor != 0 || c0.BilledTo != "partner_statement" {
		t.Fatalf("no policy: %+v %v", c0, err)
	}
	// Manual bug #6: the cancelled booking leaves the desk.
	if bk, err := s.Store.Bookings().Get(ctx, tenantID, b0.ID); err != nil || bk.State != "CANCELLED" {
		t.Fatalf("booking state after cancel: %+v %v", bk, err)
	}

	// Late: free window larger than the time to pickup → 50% of 9000.
	setCancelPolicy(t, s, tenantID, &model.CancellationPolicy{FreeHours: 24 * 30, LateFeePct: 50, NoShowFeePct: 100})
	b1 := confirmSourced66(t, s, tenantID, hotel.ID, "+351910000011", "cx-1")
	if _, err := s.Booking.Transition(ctx, tenantID, b1.RequestID, model.StateCancelled); err != nil {
		t.Fatal(err)
	}
	c1, err := s.Cancellations.Get(ctx, tenantID, b1.ID)
	if err != nil || c1.Kind != model.CancelKindLate || c1.FeeMinor != c1.BookingMinor/2 || c1.FeePct != 50 {
		t.Fatalf("late: %+v %v", c1, err)
	}
	var total, line int64
	for _, f := range folioFor66(t, s, tenantID, hotel.ID) {
		total += f.TotalMinor
		for _, l := range f.Lines {
			if l.BookingID == b1.ID {
				line = l.AmountMinor
			}
		}
	}
	if line != c1.FeeMinor || total != c1.FeeMinor {
		t.Fatalf("statement: line %d total %d want %d", line, total, c1.FeeMinor)
	}
	list, _ := s.Cancellations.List(ctx, tenantID)
	if len(list) != 2 {
		t.Fatalf("list: %+v", list)
	}

	// Bad policy refused.
	ten, _ := s.Store.Tenants().Get(ctx, tenantID)
	ten.PricingRules.Cancellation = &model.CancellationPolicy{LateFeePct: 150}
	if _, err := s.Tenants.UpdateConfig(ctx, ten); err == nil {
		t.Fatal("fee over 100% must be refused")
	}
}

func TestChargeFor(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	p := &model.CancellationPolicy{FreeHours: 24, LateFeePct: 50, NoShowFeePct: 100}
	if k, _, fee, _ := chargeFor(p, 9000, now.Add(48*time.Hour), now, false); k != model.CancelKindFree || fee != 0 {
		t.Fatalf("early: %s %d", k, fee)
	}
	if k, _, fee, _ := chargeFor(p, 9000, now.Add(5*time.Hour), now, false); k != model.CancelKindLate || fee != 4500 {
		t.Fatalf("late: %s %d", k, fee)
	}
	if k, _, fee, _ := chargeFor(p, 9000, now, now, true); k != model.CancelKindNoShow || fee != 9000 {
		t.Fatalf("no-show: %s %d", k, fee)
	}
	if _, _, fee, _ := chargeFor(nil, 9000, now, now, true); fee != 0 {
		t.Fatal("no policy charges nothing")
	}
}

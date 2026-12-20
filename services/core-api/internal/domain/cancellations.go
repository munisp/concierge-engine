package domain

// Cancellation and no-show fees (DDPortugal BKG-08, 2026-12-21). The business sets the policy in its pricing
// rules; nothing is charged without one. The charge is recorded once per booking, with the policy as it stood.

import (
	"context"
	"fmt"
	"math"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

type CancellationService struct{ s *Services }

// chargeFor works out the charge for a booking. noShow: the passenger did not show; otherwise a cancellation at now.
func chargeFor(p *model.CancellationPolicy, total int64, firstPickup, now time.Time, noShow bool) (kind string, pct int, fee int64, hours float64) {
	hours = firstPickup.Sub(now).Hours()
	switch {
	case p == nil:
		return model.CancelKindFree, 0, 0, hours
	case noShow:
		kind, pct = model.CancelKindNoShow, p.NoShowFeePct
	case hours >= float64(p.FreeHours):
		return model.CancelKindFree, 0, 0, hours
	default:
		kind, pct = model.CancelKindLate, p.LateFeePct
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return kind, pct, int64(math.Round(float64(total) * float64(pct) / 100)), hours
}

func policyWords(p *model.CancellationPolicy) string {
	if p == nil {
		return "no cancellation policy set"
	}
	return fmt.Sprintf("free until %dh before pickup, then %d%%; no-show %d%%", p.FreeHours, p.LateFeePct, p.NoShowFeePct)
}

// Record works out and stores the charge for the request's confirmed booking. Advisory: a failure is logged,
// never blocks the cancellation itself. A booking is charged once (the first record stands).
func (svc *CancellationService) Record(ctx context.Context, tenantID, requestID string, noShow bool) *model.CancellationCharge {
	b, err := svc.s.Store.Bookings().ForRequest(ctx, tenantID, requestID)
	if err != nil {
		return nil // nothing was booked: nothing to charge
	}
	if prev, err := svc.s.Store.Cancellations().Get(ctx, tenantID, b.ID); err == nil {
		return prev
	}
	q, err := svc.s.Store.Quotes().Get(ctx, tenantID, b.QuoteID)
	if err != nil {
		return nil
	}
	r, err := svc.s.Store.Requests().Get(ctx, tenantID, requestID)
	if err != nil {
		return nil
	}
	t, err := svc.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return nil
	}
	first := time.Time{}
	for _, it := range r.Items {
		if at := time.Unix(it.PickupAt, 0); it.PickupAt > 0 && (first.IsZero() || at.Before(first)) {
			first = at
		}
	}
	now := svc.s.Now()
	if first.IsZero() {
		first = now
	}
	policy := t.PricingRules.Cancellation
	kind, pct, fee, hours := chargeFor(policy, q.TotalMinor, first, now, noShow)
	c := &model.CancellationCharge{
		TenantID: tenantID, BookingID: b.ID, RequestID: requestID, Kind: kind,
		BookingMinor: q.TotalMinor, FeePct: pct, FeeMinor: fee, Currency: q.Currency,
		HoursToPickup: math.Round(hours*10) / 10, Policy: policyWords(policy), BilledTo: "none", CreatedAt: now,
	}
	if svc.adjustStatement(ctx, tenantID, b, fee) {
		c.BilledTo = "partner_statement"
	} else if fee > 0 {
		c.BilledTo = "card"
	}
	if err := svc.s.Store.Cancellations().Create(ctx, c); err != nil {
		svc.s.Audit.Log(ctx, tenantID, "system", "booking.cancellation_charge_failed", "booking", b.ID,
			map[string]any{"error": err.Error()})
		return nil
	}
	svc.s.Events.Emit(ctx, tenantID, "booking", b.ID, "booking.cancellation_charged",
		map[string]any{"kind": kind, "fee_minor": fee, "fee_pct": pct, "currency": q.Currency,
			"booking_minor": q.TotalMinor, "billed_to": c.BilledTo, "refund_due_minor": q.TotalMinor - fee})
	svc.s.Audit.Log(ctx, tenantID, "system", "booking.cancellation_charged", "booking", b.ID,
		map[string]any{"kind": kind, "fee_minor": fee, "policy": c.Policy, "hours_to_pickup": c.HoursToPickup})
	return c
}

// adjustStatement: on a bill-to-desk booking still on an OPEN statement, the booking's line becomes the fee.
// An issued statement is never rewritten (it is flagged for manual handling instead).
func (svc *CancellationService) adjustStatement(ctx context.Context, tenantID string, b *model.Booking, fee int64) bool {
	if b.SourcePartnerID == "" {
		return false
	}
	folios, err := svc.s.Store.Folios().ListForPartner(ctx, tenantID, b.SourcePartnerID)
	if err != nil {
		return false
	}
	for _, f := range folios {
		for _, l := range f.Lines {
			if l.BookingID != b.ID {
				continue
			}
			if f.State != model.FolioOpen {
				svc.s.Events.Emit(ctx, tenantID, "booking", b.ID, "channel.folio_cancellation_manual",
					map[string]any{"folio_id": f.ID, "fee_minor": fee, "reason": "statement already issued — adjust it by hand"})
				return true
			}
			_, err := svc.s.Store.Folios().Mutate(ctx, tenantID, f.ID, func(ff *model.Folio) error {
				var total int64
				for i := range ff.Lines {
					if ff.Lines[i].BookingID == b.ID {
						ff.Lines[i].AmountMinor = fee
					}
					total += ff.Lines[i].AmountMinor
				}
				ff.TotalMinor = total
				return nil
			})
			return err == nil
		}
	}
	return false
}

func (svc *CancellationService) Get(ctx context.Context, tenantID, bookingID string) (*model.CancellationCharge, error) {
	return svc.s.Store.Cancellations().Get(ctx, tenantID, bookingID)
}

func (svc *CancellationService) List(ctx context.Context, tenantID string) ([]model.CancellationCharge, error) {
	return svc.s.Store.Cancellations().List(ctx, tenantID)
}

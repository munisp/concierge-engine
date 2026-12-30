//go:build pg

package store

// DDPortugal gaps (2026-12-30): the disputes column on partner_folios, booking_amendments with RLS, and the
// new guest e-mail kinds allowed by booking_notices.

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestPGDDPGaps(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tenant := pgTenant(t, s, "pg-ddpg")
	other := pgTenant(t, s, "pg-ddpg-b")
	now := time.Now().UTC().Truncate(time.Second)

	hotel := &model.Partner{ID: newTestUUID(), TenantID: tenant, Name: "PG Dispute Hotel", Verticals: []string{"CHAUFFEUR"},
		Status: "VETTED", QualityScore: 8, PayoutRail: "MANUAL", Kind: model.PartnerKindHotel, BillToDesk: true, CreatedAt: now}
	if err := s.Partners().Create(ctx, hotel); err != nil {
		t.Fatal(err)
	}
	f := &model.Folio{ID: newTestUUID(), TenantID: tenant, PartnerID: hotel.ID, Period: "2026-12", Currency: "EUR", State: model.FolioOpen, CreatedAt: now}
	if _, err := s.Folios().AccrueLine(ctx, f, model.FolioLine{BookingID: newTestUUID(), QuoteID: newTestUUID(), AmountMinor: 9000, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Folios().Mutate(ctx, tenant, f.ID, func(f *model.Folio) error {
		f.State, f.IssuedAt = model.FolioIssued, now
		f.Disputes = []model.FolioDispute{{ID: newTestUUID(), AmountMinor: 3000, Reason: "cancelled ride", OpenedBy: "fin", OpenedAt: now}}
		return nil
	})
	if err != nil || len(got.Disputes) != 1 {
		t.Fatalf("mutate: %+v %v", got, err)
	}
	re, err := s.Folios().Get(ctx, tenant, f.ID)
	if err != nil || !re.Disputed || len(re.Disputes) != 1 || re.Disputes[0].Reason != "cancelled ride" || re.DisputedMinor() != 3000 {
		t.Fatalf("dispute round trip: %+v %v", re, err)
	}

	bid := newTestUUID()
	am := &model.BookingAmendment{ID: newTestUUID(), TenantID: tenant, BookingID: bid, Actor: "ops", Reason: "flight moved",
		Changes: []model.AmendmentChange{{Field: "pickup_at", Before: "a", After: "b"}}, CreatedAt: now}
	if err := s.Amendments().Add(ctx, am); err != nil {
		t.Fatal(err)
	}
	list, err := s.Amendments().ForBooking(ctx, tenant, bid)
	if err != nil || len(list) != 1 || list[0].Changes[0].After != "b" {
		t.Fatalf("amendments: %+v %v", list, err)
	}
	if list, _ := s.Amendments().ForBooking(ctx, other, bid); len(list) != 0 {
		t.Fatal("another business sees the amendments")
	}

	for _, kind := range []string{model.NoticeOnTheWay, model.NoticeArrived, model.NoticeChanged} {
		n := &model.BookingNotice{TenantID: tenant, BookingID: bid, Key: kind + ":1", Kind: kind, Lang: "en", Recipients: []string{"a@example.com"},
			Status: "sent", Subject: "s", SentAt: now}
		if err := s.Notices().Record(ctx, n); err != nil {
			t.Fatalf("notice kind %s: %v", kind, err)
		}
	}
}

//go:build pg

package store

// Postgres integration tests — Phase 65: partner rate cards (upsert keyed
// by tenant+partner+vertical, list, delete) and RLS isolation.

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func TestPGRateCards65(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tenant := pgTenant(t, s, "pg-rc65")
	now := time.Now().UTC().Truncate(time.Second)

	hotel := &model.Partner{ID: newTestUUID(), TenantID: tenant, Name: "PG RC Hotel",
		Verticals: []string{"CHAUFFEUR"}, Status: "VETTED", QualityScore: 8,
		PayoutRail: "MANUAL", CommissionPct: 10, Kind: model.PartnerKindHotel, CreatedAt: now}
	if err := s.Partners().Create(ctx, hotel); err != nil {
		t.Fatal(err)
	}

	// Upsert twice — one row survives with the latest value.
	card := &model.RateCard{TenantID: tenant, PartnerID: hotel.ID,
		Vertical: "CHAUFFEUR_POINT_TO_POINT", Kind: model.RateCardPctDiscount,
		Value: 10, CreatedAt: now, UpdatedAt: now}
	if err := s.RateCards().Upsert(ctx, card); err != nil {
		t.Fatal(err)
	}
	card.Value = 15
	card.UpdatedAt = now.Add(time.Minute)
	if err := s.RateCards().Upsert(ctx, card); err != nil {
		t.Fatal(err)
	}
	// A fixed card with currency round-trips too.
	fixed := &model.RateCard{TenantID: tenant, PartnerID: hotel.ID,
		Vertical: "CHAUFFEUR_HOURLY", Kind: model.RateCardFixedTotal,
		Value: 22000, Currency: "EUR", CreatedAt: now, UpdatedAt: now}
	if err := s.RateCards().Upsert(ctx, fixed); err != nil {
		t.Fatal(err)
	}

	cards, err := s.RateCards().ListForPartner(ctx, tenant, hotel.ID)
	if err != nil || len(cards) != 2 {
		t.Fatalf("list: %+v %v", cards, err)
	}
	if cards[0].Vertical != "CHAUFFEUR_HOURLY" || cards[1].Vertical != "CHAUFFEUR_POINT_TO_POINT" {
		t.Fatalf("list order: %+v", cards)
	}
	if cards[1].Value != 15 || cards[0].Currency != "EUR" {
		t.Fatalf("values: %+v", cards)
	}

	// RLS: another tenant sees nothing and cannot delete.
	other := pgTenant(t, s, "pg-rc65-b")
	if got, err := s.RateCards().ListForPartner(ctx, other, hotel.ID); err != nil || len(got) != 0 {
		t.Fatalf("cross-tenant list: %+v %v", got, err)
	}
	if err := s.RateCards().Delete(ctx, other, hotel.ID, "CHAUFFEUR_POINT_TO_POINT", ""); err != httpx.ErrNotFound {
		t.Fatalf("cross-tenant delete: %v", err)
	}

	// Delete: real then missing.
	if err := s.RateCards().Delete(ctx, tenant, hotel.ID, "CHAUFFEUR_POINT_TO_POINT", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.RateCards().Delete(ctx, tenant, hotel.ID, "CHAUFFEUR_POINT_TO_POINT", ""); err != httpx.ErrNotFound {
		t.Fatalf("delete missing: %v", err)
	}
	if got, _ := s.RateCards().ListForPartner(ctx, tenant, hotel.ID); len(got) != 1 {
		t.Fatalf("after delete: %+v", got)
	}
}

// DDPortugal BKG-08: cancellation charges — one per booking, RLS per tenant.
func TestPGCancellations(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tid := pgTenant(t, s, "pg-cx-a")
	c := &model.CancellationCharge{TenantID: tid, BookingID: "6f1c2a40-0000-4000-8000-000000000001",
		RequestID: "6f1c2a40-0000-4000-8000-000000000002", Kind: model.CancelKindLate, BookingMinor: 9000,
		FeePct: 50, FeeMinor: 4500, Currency: "EUR", HoursToPickup: 3.5, Policy: "p", BilledTo: "card",
		CreatedAt: time.Now().UTC()}
	if err := s.Cancellations().Create(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancellations().Create(ctx, c); err != httpx.ErrConflict {
		t.Fatalf("second charge: %v", err)
	}
	got, err := s.Cancellations().Get(ctx, tid, c.BookingID)
	if err != nil || got.FeeMinor != 4500 || got.Kind != model.CancelKindLate {
		t.Fatalf("get: %+v %v", got, err)
	}
	other := pgTenant(t, s, "pg-cx-b")
	if l, _ := s.Cancellations().List(ctx, other); len(l) != 0 {
		t.Fatalf("cross-tenant: %+v", l)
	}
}

// DDPortugal BKG-08: a cancelled booking's statement line becomes the fee — only on an OPEN statement.
func TestPGFolioSetLineAmount(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tenant := pgTenant(t, s, "pg-cx-folio")
	now := time.Now().UTC().Truncate(time.Second)
	hotel := &model.Partner{ID: newTestUUID(), TenantID: tenant, Name: "PG Cancel Hotel", Verticals: []string{"CHAUFFEUR"},
		Status: "VETTED", PayoutRail: "MANUAL", Kind: model.PartnerKindHotel, BillToDesk: true, CreatedAt: now}
	if err := s.Partners().Create(ctx, hotel); err != nil {
		t.Fatal(err)
	}
	f := &model.Folio{ID: newTestUUID(), TenantID: tenant, PartnerID: hotel.ID, Period: "2026-12", Currency: "EUR",
		State: model.FolioOpen, CreatedAt: now}
	b1, b2 := newTestUUID(), newTestUUID()
	for _, l := range []model.FolioLine{{BookingID: b1, QuoteID: newTestUUID(), GuestName: "A", AmountMinor: 9000, CreatedAt: now},
		{BookingID: b2, QuoteID: newTestUUID(), GuestName: "B", AmountMinor: 8000, CreatedAt: now}} {
		if _, err := s.Folios().AccrueLine(ctx, f, l); err != nil {
			t.Fatal(err)
		}
	}
	fs, _ := s.Folios().ListForPartner(ctx, tenant, hotel.ID)
	id := fs[0].ID
	if err := s.Folios().SetLineAmount(ctx, tenant, id, b1, 4500); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Folios().Get(ctx, tenant, id)
	if got.TotalMinor != 12500 || got.Lines[0].AmountMinor != 4500 || got.Lines[1].AmountMinor != 8000 {
		t.Fatalf("after: total %d lines %+v", got.TotalMinor, got.Lines)
	}
	if err := s.Folios().SetLineAmount(ctx, tenant, id, newTestUUID(), 1); err != httpx.ErrNotFound {
		t.Fatalf("unknown booking: %v", err)
	}
	if _, err := s.Folios().Mutate(ctx, tenant, id, func(ff *model.Folio) error { ff.State = model.FolioIssued; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := s.Folios().SetLineAmount(ctx, tenant, id, b2, 0); err != httpx.ErrConflict {
		t.Fatalf("issued statement must not change: %v", err)
	}
}

// DDPortugal guest e-mails: settings round-trip, one notice per key, plate/phone columns.
func TestPGNotices(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tid := pgTenant(t, s, "pg-notices")
	if _, err := s.Notices().GetSettings(ctx, tid); err != httpx.ErrNotFound {
		t.Fatalf("unset settings: %v", err)
	}
	st := &model.NoticeSettings{TenantID: tid, Enabled: true, CopyTo: "ops@x.example", Terms: map[string]string{"pt": "Termos"}, UpdatedAt: time.Now().UTC()}
	if err := s.Notices().PutSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	got, err := s.Notices().GetSettings(ctx, tid)
	if err != nil || !got.Enabled || got.Terms["pt"] != "Termos" {
		t.Fatalf("settings: %+v %v", got, err)
	}
	b := newTestUUID()
	n := &model.BookingNotice{TenantID: tid, BookingID: b, Key: "confirmation", Kind: "confirmation", Lang: "pt",
		Recipients: []string{"a@x.example"}, Status: "sent", Subject: "S", SentAt: time.Now().UTC()}
	if err := s.Notices().Record(ctx, n); err != nil {
		t.Fatal(err)
	}
	if err := s.Notices().Record(ctx, n); err != httpx.ErrConflict {
		t.Fatalf("second: %v", err)
	}
	if has, _ := s.Notices().Has(ctx, tid, b, "confirmation"); !has {
		t.Fatal("has")
	}
	if l, _ := s.Notices().ForBooking(ctx, tid, b); len(l) != 1 || l[0].Recipients[0] != "a@x.example" {
		t.Fatalf("list: %+v", l)
	}
	f := &model.FleetResource{ID: newTestUUID(), TenantID: tid, Kind: "VEHICLE", Label: "E Class", Plate: "AA-00-BB", Active: true}
	if err := s.Dispatch().AddFleetResource(ctx, f); err != nil {
		t.Fatal(err)
	}
	if err := s.Dispatch().SetFleetPlate(ctx, tid, f.ID, "BC-22-DO"); err != nil {
		t.Fatal(err)
	}
	c := &model.CrewMember{ID: newTestUUID(), TenantID: tid, FullName: "D S", Phone: "+351961000000", Active: true}
	if err := s.Dispatch().AddCrewMember(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := s.Dispatch().SetCrewPhone(ctx, tid, c.ID, "+351961263475"); err != nil {
		t.Fatal(err)
	}
	fl, _ := s.Dispatch().ListFleet(ctx, tid)
	cr, _ := s.Dispatch().ListCrew(ctx, tid)
	if len(fl) != 1 || fl[0].Plate != "BC-22-DO" || len(cr) != 1 || cr[0].Phone != "+351961263475" {
		t.Fatalf("plate/phone: %+v %+v", fl, cr)
	}
	other := pgTenant(t, s, "pg-notices-b")
	if err := s.Dispatch().SetFleetPlate(ctx, other, f.ID, "X"); err != httpx.ErrNotFound {
		t.Fatalf("cross-tenant plate: %v", err)
	}
}

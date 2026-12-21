//go:build pg

package store

// Postgres integration — DDPortugal Release 2: booking costs/extras and per-business settings, with RLS.

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func TestPGMoneyAndSettings(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tid := pgTenant(t, s, "pg-money")
	other := pgTenant(t, s, "pg-money-other")
	b := newTestUUID()
	e := &model.MoneyEntry{ID: newTestUUID(), TenantID: tid, BookingID: b, Side: "extra", Category: "waiting", Quantity: 90,
		UnitMinor: 50, AmountMinor: 1500, Currency: "EUR", Note: "airport", OnStatement: true, CreatedBy: "qa", CreatedAt: time.Now().UTC()}
	if err := s.Money().Add(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := s.Money().Add(ctx, e); err != httpx.ErrConflict {
		t.Fatalf("second add: %v", err)
	}
	if err := s.Money().Add(ctx, &model.MoneyEntry{ID: newTestUUID(), TenantID: tid, BookingID: b, Side: "cost", Category: "fuel",
		AmountMinor: 1200, Currency: "EUR", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	list, err := s.Money().List(ctx, tid, b)
	if err != nil || len(list) != 2 || list[0].AmountMinor != 1500 || !list[0].OnStatement || list[0].Quantity != 90 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if all, _ := s.Money().List(ctx, tid, ""); len(all) != 2 {
		t.Fatalf("all: %d", len(all))
	}
	if l, _ := s.Money().List(ctx, other, ""); len(l) != 0 {
		t.Fatal("another business sees the entries")
	}
	if _, err := s.Money().Get(ctx, other, e.ID); err != httpx.ErrNotFound {
		t.Fatalf("other get: %v", err)
	}
	if _, err := s.Money().Get(ctx, tid, "not-a-uuid"); err != httpx.ErrNotFound {
		t.Fatalf("bad id: %v", err)
	}
	if err := s.Money().Delete(ctx, other, e.ID); err != httpx.ErrNotFound {
		t.Fatalf("other delete: %v", err)
	}
	if err := s.Money().Delete(ctx, tid, e.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Settings().Get(ctx, tid, "profit"); err != httpx.ErrNotFound {
		t.Fatalf("unset: %v", err)
	}
	if err := s.Settings().Put(ctx, tid, "profit", []byte(`{"overhead":{"method":"none"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.Settings().Put(ctx, tid, "profit", []byte(`{"overhead":{"method":"per_booking","amount_minor":500}}`)); err != nil {
		t.Fatal(err)
	}
	raw, err := s.Settings().Get(ctx, tid, "profit")
	if err != nil || len(raw) == 0 || string(raw[:1]) != "{" {
		t.Fatalf("get: %s %v", raw, err)
	}
	if _, err := s.Settings().Get(ctx, other, "profit"); err != httpx.ErrNotFound {
		t.Fatalf("other settings: %v", err)
	}
}

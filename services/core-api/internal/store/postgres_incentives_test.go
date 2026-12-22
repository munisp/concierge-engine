//go:build pg

package store

// Postgres integration — DDPortugal partner incentives: targets and awards, with RLS.

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func TestPGIncentives(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tid := pgTenant(t, s, "pg-inc")
	other := pgTenant(t, s, "pg-inc-other")
	now := time.Now().UTC().Truncate(time.Second)
	partner := newTestUUID()
	base := int64(500000)
	tg := &model.PartnerTarget{TenantID: tid, PartnerID: partner, Period: "2026-12", TargetMinor: 900000, BaselineMinor: &base, Currency: "EUR", UpdatedAt: now}
	if err := s.Incentives().PutTarget(ctx, tg); err != nil {
		t.Fatal(err)
	}
	tg.TargetMinor, tg.BaselineMinor = 1000000, nil
	if err := s.Incentives().PutTarget(ctx, tg); err != nil {
		t.Fatal(err)
	}
	list, err := s.Incentives().Targets(ctx, tid, "2026-12")
	if err != nil || len(list) != 1 || list[0].TargetMinor != 1000000 || list[0].BaselineMinor != nil {
		t.Fatalf("targets: %+v %v", list, err)
	}
	if l, _ := s.Incentives().Targets(ctx, other, ""); len(l) != 0 {
		t.Fatal("another business sees the targets")
	}
	if err := s.Incentives().DeleteTarget(ctx, other, partner, "2026-12"); err != httpx.ErrNotFound {
		t.Fatalf("other delete: %v", err)
	}
	a := &model.IncentiveAward{ID: newTestUUID(), TenantID: tid, PartnerID: partner, Period: "2026-12", Tier: "silver", ActualMinor: 650000,
		BaselineMinor: 500000, GrowthPct: 30, CreditMinor: 13000, Currency: "EUR", Status: "pending", CreatedBy: "qa", CreatedAt: now}
	if err := s.Incentives().AddAward(ctx, a); err != nil {
		t.Fatal(err)
	}
	dup := *a
	dup.ID = newTestUUID()
	if err := s.Incentives().AddAward(ctx, &dup); err != httpx.ErrConflict {
		t.Fatalf("second award: %v", err)
	}
	a.Status, a.FolioID, a.AppliedAt = "applied", newTestUUID(), now
	if err := s.Incentives().UpdateAward(ctx, a); err != nil {
		t.Fatal(err)
	}
	aw, err := s.Incentives().Awards(ctx, tid, "")
	if err != nil || len(aw) != 1 || aw[0].Status != "applied" || !aw[0].AppliedAt.Equal(now) || aw[0].GrowthPct != 30 {
		t.Fatalf("awards: %+v %v", aw, err)
	}
	if l, _ := s.Incentives().Awards(ctx, other, ""); len(l) != 0 {
		t.Fatal("another business sees the awards")
	}
	if err := s.Incentives().DeleteTarget(ctx, tid, partner, "2026-12"); err != nil {
		t.Fatal(err)
	}
}

//go:build pg

package store

// DDPortugal gaps wave 2 (2026-12-30): booking_notices.external_ref + Recent, Requests.Since,
// Attribution.FirstChannels and Amendments.CountSince against real Postgres with RLS.

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestPGDDPGaps2(t *testing.T) {
	s := pgTestStore(t)
	ctx := context.Background()
	tenant := pgTenant(t, s, "pg-ddpg2")
	other := pgTenant(t, s, "pg-ddpg2-b")
	now := time.Now().UTC().Truncate(time.Second)

	bid := newTestUUID()
	n := &model.BookingNotice{TenantID: tenant, BookingID: bid, Key: "confirmation", Kind: model.NoticeConfirmation, Lang: "en",
		Recipients: []string{"a@example.com"}, Status: "sent", Subject: "s", SentAt: now, ExternalRef: "msg-42"}
	if err := s.Notices().Record(ctx, n); err != nil {
		t.Fatal(err)
	}
	rec, err := s.Notices().Recent(ctx, tenant, now.Add(-time.Hour), 10)
	if err != nil || len(rec) != 1 || rec[0].ExternalRef != "msg-42" {
		t.Fatalf("recent: %+v %v", rec, err)
	}
	if rec, _ := s.Notices().Recent(ctx, other, now.Add(-time.Hour), 10); len(rec) != 0 {
		t.Fatal("another business sees the notices")
	}

	c := &model.Client{ID: newTestUUID(), TenantID: tenant, FullName: "Ana Since", CreatedAt: now}
	if err := s.Clients().Upsert(ctx, c); err != nil {
		t.Fatal(err)
	}
	req := &model.ServiceRequest{ID: newTestUUID(), TenantID: tenant, ClientID: c.ID, State: "NEW", Version: 1, IdempotencyKey: "pg-since-1",
		Items: []model.ServiceItem{{ID: newTestUUID(), TenantID: tenant, Vertical: "CHAUFFEUR_POINT_TO_POINT"}}, CreatedAt: now, UpdatedAt: now}
	if err := s.Requests().Create(ctx, req); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Requests().Since(ctx, tenant, now.Add(-time.Minute), 10); err != nil || len(got) != 1 || len(got[0].Items) != 1 {
		t.Fatalf("since: %+v %v", got, err)
	}
	if got, _ := s.Requests().Since(ctx, tenant, now.Add(time.Minute), 10); len(got) != 0 {
		t.Fatal("since returned an older request")
	}

	_ = s.Attribution().Track(ctx, &model.AttributionEvent{TenantID: tenant, Kind: "lead_captured", Channel: "instagram", Campaign: "summer", ClientID: c.ID, At: now.Add(-time.Hour)})
	_ = s.Attribution().Track(ctx, &model.AttributionEvent{TenantID: tenant, Kind: "request_created", Channel: "web", ClientID: c.ID, At: now})
	fc, err := s.Attribution().FirstChannels(ctx, tenant, []string{c.ID})
	if err != nil || fc[c.ID] != [2]string{"instagram", "summer"} {
		t.Fatalf("first channels: %+v %v", fc, err)
	}

	for i := 0; i < 2; i++ {
		_ = s.Amendments().Add(ctx, &model.BookingAmendment{ID: newTestUUID(), TenantID: tenant, BookingID: bid, Actor: "ops", Reason: "r",
			Changes: []model.AmendmentChange{{Field: "notes", After: "x"}}, CreatedAt: now})
	}
	cnt, err := s.Amendments().CountSince(ctx, tenant, now.Add(-time.Minute))
	if err != nil || cnt[bid] != 2 {
		t.Fatalf("count since: %+v %v", cnt, err)
	}
}

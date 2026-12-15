package domain

// Ledger replay (test round 3, 15 Dec 2026): a statement payment recorded
// while the ledger adapter is down lands in the Postgres mirror only. The
// replay sweep re-sends it with its original idempotency key once the
// ledger is back — exactly once — and a posting stuck for 10+ minutes
// raises ledger.posting_stuck.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLedgerReplayAfterOutage(t *testing.T) {
	clock := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	s := testServices(t, Deps{Now: func() time.Time { return clock }})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	_, f := deskPartner67(t, s, tenantID, "Replay Hotel", "+31695550003", "rp-a", 2*24*time.Hour)

	// Outage: nothing listens on the adapter address.
	s.Ledger = NewLedgerClient("http://127.0.0.1:1")
	if _, err := s.Folios.RecordPayment(ctx, tenantID, f.ID, f.OutstandingMinor(), "bank_transfer", "OUTAGE"); err != nil {
		t.Fatal(err)
	}
	unposted, _ := s.Store.Payments().UnpostedPostings(ctx, tenantID, 100)
	if len(unposted) != 2 {
		t.Fatalf("want the net + fee postings waiting for the ledger, got %d", len(unposted))
	}

	// Still down 11 minutes later: the sweep reports them stuck (once).
	clock = clock.Add(11 * time.Minute)
	if posted, stuck, err := s.Payments.ReplayUnposted(ctx, tenantID, 100); err != nil || posted != 0 || stuck != 2 {
		t.Fatalf("while down: posted=%d stuck=%d err=%v", posted, stuck, err)
	}
	s.Payments.ReplayUnposted(ctx, tenantID, 100) // a second sweep must not alert again
	alerts := 0
	entries, _ := s.Store.Audit().List(ctx, tenantID, 500)
	for _, e := range entries {
		if e.Action == "ledger.posting_stuck" {
			alerts++
		}
	}
	if alerts != 2 {
		t.Fatalf("stuck alerts in the audit log: %d, want 2 (one per posting)", alerts)
	}

	// Ledger back: a fake adapter that, like the real one, derives the
	// transfer id from the idempotency key.
	var mu sync.Mutex
	calls := map[string]int{}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			IdempotencyKey string `json:"idempotency_key"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		calls[body.IdempotencyKey]++
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"transfer_id": "tb-" + body.IdempotencyKey})
	}))
	defer fake.Close()
	s.Ledger = NewLedgerClient(fake.URL)
	if posted, stuck, err := s.Payments.ReplayUnposted(ctx, tenantID, 100); err != nil || posted != 2 || stuck != 0 {
		t.Fatalf("after recovery: posted=%d stuck=%d err=%v", posted, stuck, err)
	}
	if posted, _, _ := s.Payments.ReplayUnposted(ctx, tenantID, 100); posted != 0 {
		t.Fatalf("a second sweep re-posted %d", posted)
	}
	ps, _ := s.Payments.Postings(ctx, tenantID)
	for _, p := range ps {
		if strings.HasPrefix(p.IdempotencyKey, "folio:") {
			if p.TBTransferID != "tb-"+p.IdempotencyKey || calls[p.IdempotencyKey] != 1 {
				t.Fatalf("posting %s: tb=%q sent %d times", p.IdempotencyKey, p.TBTransferID, calls[p.IdempotencyKey])
			}
		}
	}
}

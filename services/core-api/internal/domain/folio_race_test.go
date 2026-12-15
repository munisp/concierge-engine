package domain

// Simultaneous statement payments (test round 2, 15 Dec 2026): two staff
// recording the same full payment at once both succeeded and the ledger
// moved twice. Now exactly one succeeds, the rest get ErrConflict, and the
// ledger moves exactly the statement total once.

import (
	"context"
	"sync"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func TestFolioSimultaneousPayments(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	_, f := deskPartner67(t, s, tenantID, "Race Hotel", "+31695550001", "race-a", 2*24*time.Hour)
	total := f.OutstandingMinor()

	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = s.Folios.RecordPayment(ctx, tenantID, f.ID, total, "bank_transfer", "SAME-REF")
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch err {
		case nil:
			ok++
		case httpx.ErrConflict:
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d of 8 simultaneous full payments accepted, want 1", ok)
	}
	got, _ := s.Folios.Get(ctx, tenantID, f.ID)
	if got.State != model.FolioSettled || len(got.Payments) != 1 || got.PaidMinor() != total {
		t.Fatalf("folio after race: %+v", got)
	}
	if net, fee := folioPostings70(t, s, tenantID, f.ID); net+fee != total {
		t.Fatalf("ledger moved %d for a %d statement", net+fee, total)
	}
}

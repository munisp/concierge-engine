package domain

// Ledger replay (test round 3, 15 Dec 2026). When the ledger adapter or
// TigerBeetle is unreachable, PaymentService.post still saves the Postgres
// mirror row (with no TigerBeetle transfer id) and emits
// ledger.posting_pending — but nothing used to pick those rows up, so the
// money truth silently drifted from the mirror after any blip.
//
// ReplayUnposted re-sends every such row with its ORIGINAL idempotency key.
// The adapter derives the TigerBeetle transfer id from that key and treats
// "already exists" as success, so a replay of a posting whose first attempt
// actually landed (reply lost) can never post the money twice.
//
// A row still unposted after LedgerStuckAfter raises ledger.posting_stuck
// (event + audit row) once per process, so an operator hears about it.

import (
	"context"
	"sync"
	"time"
)

const LedgerStuckAfter = 10 * time.Minute

// alerted remembers which stuck postings were already reported.
var ledgerStuckAlerted sync.Map

// Enabled reports whether a ledger adapter is configured at all (tests and
// some dev setups run without one; there is nothing to replay to).
func (c *LedgerClient) Enabled() bool { return c != nil && c.base != "" }

// ReplayUnposted posts up to limit stuck mirror rows of one tenant to
// TigerBeetle. Returns how many landed and how many are still stuck.
func (svc *PaymentService) ReplayUnposted(ctx context.Context, tenantID string, limit int) (posted, stuck int, err error) {
	if !svc.s.Ledger.Enabled() {
		return 0, 0, nil
	}
	rows, err := svc.s.Store.Payments().UnpostedPostings(ctx, tenantID, limit)
	if err != nil {
		return 0, 0, err
	}
	for i := range rows {
		lp := &rows[i]
		transferID, perr := svc.s.Ledger.Post(ctx, lp)
		if perr == nil && transferID != "" {
			if err := svc.s.Store.Payments().SetTBTransferID(ctx, tenantID, lp.ID, transferID); err != nil {
				return posted, stuck, err
			}
			posted++
			ledgerStuckAlerted.Delete(lp.ID)
			svc.s.Events.Emit(ctx, tenantID, "ledger", lp.ID, "ledger.posting_replayed",
				map[string]any{"idempotency_key": lp.IdempotencyKey, "amount_minor": lp.AmountMinor,
					"currency": lp.Currency, "transfer_id": transferID})
			continue
		}
		if svc.s.Now().Sub(lp.CreatedAt) < LedgerStuckAfter {
			continue // young: the next sweep retries quietly
		}
		stuck++
		if _, done := ledgerStuckAlerted.LoadOrStore(lp.ID, true); done {
			continue
		}
		reason := "no transfer id returned"
		if perr != nil {
			reason = perr.Error()
		}
		detail := map[string]any{"posting_id": lp.ID, "idempotency_key": lp.IdempotencyKey,
			"debit": lp.DebitCode, "credit": lp.CreditCode, "amount_minor": lp.AmountMinor,
			"currency": lp.Currency, "since": lp.CreatedAt.UTC().Format(time.RFC3339), "error": reason}
		svc.s.Events.Emit(ctx, tenantID, "ledger", lp.ID, "ledger.posting_stuck", detail)
		svc.s.Audit.Log(ctx, tenantID, "system", "ledger.posting_stuck", "ledger", lp.ID, detail)
	}
	return posted, stuck, nil
}

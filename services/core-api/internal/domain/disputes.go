package domain

// DDPortugal FIN-06 (2026-12-30): disputed statements. A partner queries an issued statement; staff record
// it, the balance in question shows apart in the ageing report and reminders stop until it is resolved.

import (
	"context"
	"strings"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// OpenDispute records a query on an ISSUED statement. amountMinor 0 = the whole balance.
func (svc *FolioService) OpenDispute(ctx context.Context, tenantID, folioID, actor string, amountMinor int64, reason string) (*model.Folio, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > 500 || amountMinor < 0 {
		return nil, bad("give the reason for the dispute (up to 500 characters) and an amount of 0 or more")
	}
	d := model.FolioDispute{ID: NewID(), AmountMinor: amountMinor, Reason: reason, OpenedBy: actorOr(actor), OpenedAt: svc.s.Now()}
	f, err := svc.s.Store.Folios().Mutate(ctx, tenantID, folioID, func(f *model.Folio) error {
		if f.State != model.FolioIssued {
			return bad("only an issued, unpaid statement can be disputed")
		}
		if f.OpenDispute() != nil {
			return bad("this statement already has an open dispute")
		}
		if f.OutstandingMinor() == 0 {
			return bad("nothing is owed on this statement")
		}
		if amountMinor > f.OutstandingMinor() {
			return bad("the disputed amount is more than the balance")
		}
		f.Disputes = append(f.Disputes, d)
		return nil
	})
	if err != nil {
		return nil, err
	}
	f.Disputed = true
	svc.s.Audit.Log(ctx, tenantID, d.OpenedBy, "folio.dispute_opened", "partner", f.PartnerID,
		map[string]any{"folio_id": f.ID, "dispute_id": d.ID, "amount_minor": amountMinor, "reason": reason})
	return f, nil
}

// ResolveDispute closes the open dispute with a note of the outcome (for example "credit note issued").
func (svc *FolioService) ResolveDispute(ctx context.Context, tenantID, folioID, actor, resolution string) (*model.Folio, error) {
	resolution = strings.TrimSpace(resolution)
	if resolution == "" || len(resolution) > 500 {
		return nil, bad("say how the dispute was resolved (up to 500 characters)")
	}
	var id string
	f, err := svc.s.Store.Folios().Mutate(ctx, tenantID, folioID, func(f *model.Folio) error {
		d := f.OpenDispute()
		if d == nil {
			return httpx.ErrConflict
		}
		d.Resolution, d.ResolvedBy, d.ResolvedAt, id = resolution, actorOr(actor), svc.s.Now(), d.ID
		return nil
	})
	if err != nil {
		return nil, err
	}
	f.Disputed = false
	svc.s.Audit.Log(ctx, tenantID, actorOr(actor), "folio.dispute_resolved", "partner", f.PartnerID,
		map[string]any{"folio_id": f.ID, "dispute_id": id, "resolution": resolution})
	return f, nil
}

func actorOr(a string) string {
	if strings.TrimSpace(a) == "" {
		return "operator"
	}
	return a
}

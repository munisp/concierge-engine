//go:build pg

package store

import (
	"context"
	"encoding/json"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func (p *postgres) Amendments() AmendmentStore { return pgAmendments{p} }

type pgAmendments struct{ p *postgres }

func (s pgAmendments) Add(ctx context.Context, a *model.BookingAmendment) error {
	ch, err := json.Marshal(a.Changes)
	if err != nil {
		return err
	}
	tx, err := s.p.tenantTx(ctx, a.TenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO booking_amendments (tenant_id, id, booking_id, actor, reason, changes, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, a.TenantID, a.ID, a.BookingID, a.Actor, a.Reason, string(ch), a.CreatedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func (s pgAmendments) ForBooking(ctx context.Context, tenantID, bookingID string) ([]model.BookingAmendment, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id, actor, reason, changes, created_at FROM booking_amendments
		WHERE tenant_id=$1 AND booking_id=$2 ORDER BY created_at`, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.BookingAmendment{}
	for rows.Next() {
		a := model.BookingAmendment{TenantID: tenantID, BookingID: bookingID}
		var ch []byte
		if err := rows.Scan(&a.ID, &a.Actor, &a.Reason, &ch, &a.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(ch, &a.Changes)
		out = append(out, a)
	}
	return out, tx.Commit()
}

func (s pgAmendments) CountSince(ctx context.Context, tenantID string, from time.Time) (map[string]int, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT booking_id::text, count(*) FROM booking_amendments
		WHERE tenant_id=$1 AND created_at >= $2 GROUP BY booking_id`, tenantID, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, tx.Commit()
}

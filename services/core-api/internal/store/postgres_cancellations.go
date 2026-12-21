//go:build pg

package store

import (
	"context"
	"database/sql"
	"errors"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (p *postgres) Cancellations() CancellationStore { return pgCancellations{p} }

type pgCancellations struct{ p *postgres }

const cancelCols = `tenant_id, booking_id, request_id, kind, booking_minor, fee_pct, fee_minor, currency,
	hours_to_pickup, policy, billed_to, created_at`

func (s pgCancellations) Create(ctx context.Context, c *model.CancellationCharge) error {
	tx, err := s.p.tenantTx(ctx, c.TenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO booking_cancellations (`+cancelCols+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT (tenant_id, booking_id) DO NOTHING`,
		c.TenantID, c.BookingID, c.RequestID, c.Kind, c.BookingMinor, c.FeePct, c.FeeMinor, c.Currency,
		c.HoursToPickup, c.Policy, c.BilledTo, c.CreatedAt)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrConflict
	}
	return tx.Commit()
}

func scanCancel(sc interface{ Scan(...any) error }) (*model.CancellationCharge, error) {
	var c model.CancellationCharge
	err := sc.Scan(&c.TenantID, &c.BookingID, &c.RequestID, &c.Kind, &c.BookingMinor, &c.FeePct, &c.FeeMinor,
		&c.Currency, &c.HoursToPickup, &c.Policy, &c.BilledTo, &c.CreatedAt)
	return &c, err
}

func (s pgCancellations) Get(ctx context.Context, tenantID, bookingID string) (*model.CancellationCharge, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	c, err := scanCancel(tx.QueryRowContext(ctx, `SELECT `+cancelCols+` FROM booking_cancellations
		WHERE tenant_id=$1 AND booking_id=$2`, tenantID, bookingID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return c, tx.Commit()
}

func (s pgCancellations) List(ctx context.Context, tenantID string) ([]model.CancellationCharge, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT `+cancelCols+` FROM booking_cancellations
		WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 500`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.CancellationCharge{}
	for rows.Next() {
		c, err := scanCancel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

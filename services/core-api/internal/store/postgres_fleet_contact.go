//go:build pg

package store

import (
	"context"

	"concierge-engine/services/core-api/internal/httpx"
)

func (s pgDispatch) SetFleetPlate(ctx context.Context, tenantID, id, plate string) error {
	return s.setOne(ctx, tenantID, `UPDATE fleet_resources SET plate = $2 WHERE id = $1`, id, plate)
}

func (s pgDispatch) SetCrewPhone(ctx context.Context, tenantID, id, phone string) error {
	return s.setOne(ctx, tenantID, `UPDATE crew_members SET phone = $2 WHERE id = $1`, id, phone)
}

func (s pgDispatch) setOne(ctx context.Context, tenantID, q, id, v string) error {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, q, id, v)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	return tx.Commit()
}

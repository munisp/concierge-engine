//go:build pg

package store

import (
	"context"

	"concierge-engine/services/core-api/internal/httpx"
)

func (s pgDispatch) SetCrewVetted(ctx context.Context, tenantID, id string, vetted bool) error {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE crew_members SET vetted = $2, vetted_at = CASE WHEN $2 THEN now() ELSE NULL END WHERE id = $1`, id, vetted)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	return tx.Commit()
}

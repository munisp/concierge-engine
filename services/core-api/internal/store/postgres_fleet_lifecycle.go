//go:build pg

package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"concierge-engine/services/core-api/internal/httpx"
)

func (s pgDispatch) SetFleetActive(ctx context.Context, tenantID, id string, active bool) error {
	return s.setMany(ctx, tenantID, `UPDATE fleet_resources SET active = $2 WHERE id = $1`, id, active)
}

func (s pgDispatch) SetCrewActive(ctx context.Context, tenantID, id string, active bool) error {
	return s.setMany(ctx, tenantID, `UPDATE crew_members SET active = $2 WHERE id = $1`, id, active)
}

// deleteUnused removes one car or chauffeur that no assignment ever used (trip history keeps the row
// otherwise: ErrHasTrips), plus its documents, shifts and crew vehicle links, in one transaction.
func (s pgDispatch) deleteUnused(ctx context.Context, tenantID, id, table, usedBy string, cleanup ...string) error {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var exists, used bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE id::text = $1)`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return httpx.ErrNotFound
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM assignments WHERE `+usedBy+`::text = $1)`, id).Scan(&used); err != nil {
		return err
	}
	if used {
		return ErrHasTrips
	}
	for _, q := range cleanup {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE id::text = $1`, id); err != nil {
		if isForeignKeyViolation(err) {
			return ErrHasTrips
		}
		return err
	}
	return tx.Commit()
}

func (s pgDispatch) DeleteFleetResource(ctx context.Context, tenantID, id string) error {
	return s.deleteUnused(ctx, tenantID, id, "fleet_resources", "fleet_resource_id",
		`DELETE FROM fleet_records WHERE subject_kind = 'vehicle' AND subject_id = $1`,
		`UPDATE crew_members SET vehicle_ids = vehicle_ids - $1::text WHERE vehicle_ids ? $1::text`)
}

func (s pgDispatch) DeleteCrewMember(ctx context.Context, tenantID, id string) error {
	return s.deleteUnused(ctx, tenantID, id, "crew_members", "crew_member_id",
		`DELETE FROM fleet_records WHERE subject_kind = 'chauffeur' AND subject_id = $1`,
		`DELETE FROM crew_shifts WHERE crew_id = $1`)
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

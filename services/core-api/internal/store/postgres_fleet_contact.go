//go:build pg

package store

import (
	"context"
	"encoding/json"

	"concierge-engine/services/core-api/internal/httpx"
)

func (s pgDispatch) SetFleetPlate(ctx context.Context, tenantID, id, plate string) error {
	return s.setOne(ctx, tenantID, `UPDATE fleet_resources SET plate = $2 WHERE id = $1`, id, plate)
}

func (s pgDispatch) SetCrewPhone(ctx context.Context, tenantID, id, phone string) error {
	return s.setOne(ctx, tenantID, `UPDATE crew_members SET phone = $2 WHERE id = $1`, id, phone)
}

func (s pgDispatch) SetFleetDetails(ctx context.Context, tenantID, id string, capacity int, features []string) error {
	if features == nil {
		features = []string{}
	}
	fj, _ := json.Marshal(features)
	return s.setMany(ctx, tenantID, `UPDATE fleet_resources SET capacity = $2, features = $3 WHERE id = $1`, id, capacity, fj)
}

func (s pgDispatch) SetCrewDetails(ctx context.Context, tenantID, id, email string, vehicleIDs []string) error {
	if vehicleIDs == nil {
		vehicleIDs = []string{}
	}
	vj, _ := json.Marshal(vehicleIDs)
	return s.setMany(ctx, tenantID, `UPDATE crew_members SET email = $2, vehicle_ids = $3 WHERE id = $1`, id, email, vj)
}

func (s pgDispatch) SetCrewPhoto(ctx context.Context, tenantID, id, photoURL string) error {
	return s.setOne(ctx, tenantID, `UPDATE crew_members SET photo_url = $2 WHERE id = $1`, id, photoURL)
}

func (s pgDispatch) setMany(ctx context.Context, tenantID, q string, args ...any) error {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	return tx.Commit()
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

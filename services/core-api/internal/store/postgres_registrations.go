//go:build pg

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (p *postgres) Registrations() RegistrationStore { return pgRegistrations{p} }

type pgRegistrations struct{ p *postgres }

func (s pgRegistrations) Create(ctx context.Context, r *model.BusinessRegistration) error {
	doc, _ := json.Marshal(r)
	_, err := s.p.db.ExecContext(ctx, `INSERT INTO business_registrations (id, email, status, doc, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$5) ON CONFLICT (id) DO NOTHING`, r.ID, r.Email, r.Status, doc, r.CreatedAt)
	return err
}

func (s pgRegistrations) Get(ctx context.Context, id string) (*model.BusinessRegistration, error) {
	var raw []byte
	err := s.p.db.QueryRowContext(ctx, `SELECT doc FROM business_registrations WHERE id=$1`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var r model.BusinessRegistration
	return &r, json.Unmarshal(raw, &r)
}

func (s pgRegistrations) Update(ctx context.Context, r *model.BusinessRegistration) error {
	doc, _ := json.Marshal(r)
	res, err := s.p.db.ExecContext(ctx, `UPDATE business_registrations SET status=$2, doc=$3, updated_at=now() WHERE id=$1`, r.ID, r.Status, doc)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	return nil
}

func (s pgRegistrations) query(ctx context.Context, q string, args ...any) ([]model.BusinessRegistration, error) {
	rows, err := s.p.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.BusinessRegistration{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var r model.BusinessRegistration
		if json.Unmarshal(raw, &r) == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (s pgRegistrations) List(ctx context.Context, status string, limit int) ([]model.BusinessRegistration, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	return s.query(ctx, `SELECT doc FROM business_registrations WHERE ($1='' OR status=$1) ORDER BY created_at DESC LIMIT $2`, status, limit)
}

func (s pgRegistrations) ByEmail(ctx context.Context, email string) ([]model.BusinessRegistration, error) {
	return s.query(ctx, `SELECT doc FROM business_registrations WHERE lower(email)=lower($1) ORDER BY created_at DESC LIMIT 50`, email)
}

//go:build pg

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (p *postgres) LiveryOSLinks() LiveryOSLinkStore { return pgLiveryLinks{p} }

type pgLiveryLinks struct{ p *postgres }

func (s pgLiveryLinks) Put(ctx context.Context, l *model.LiveryOSLink) error {
	doc, _ := json.Marshal(l)
	_, err := s.p.db.ExecContext(ctx, `INSERT INTO liveryos_links (tenant_id, fleet_id, doc, created_at, updated_at)
		VALUES ($1,$2,$3,$4,now()) ON CONFLICT (tenant_id) DO UPDATE SET fleet_id=EXCLUDED.fleet_id, doc=EXCLUDED.doc, updated_at=now()`,
		l.TenantID, l.FleetID, doc, l.CreatedAt)
	if err != nil && strings.Contains(err.Error(), "liveryos_links_fleet") {
		return httpx.ErrConflict
	}
	return err
}

func (s pgLiveryLinks) one(ctx context.Context, q string, arg string) (*model.LiveryOSLink, error) {
	var raw []byte
	err := s.p.db.QueryRowContext(ctx, q, arg).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var l model.LiveryOSLink
	return &l, json.Unmarshal(raw, &l)
}

func (s pgLiveryLinks) Get(ctx context.Context, tenantID string) (*model.LiveryOSLink, error) {
	return s.one(ctx, `SELECT doc FROM liveryos_links WHERE tenant_id=$1`, tenantID)
}

func (s pgLiveryLinks) ByFleet(ctx context.Context, fleetID string) (*model.LiveryOSLink, error) {
	return s.one(ctx, `SELECT doc FROM liveryos_links WHERE fleet_id=$1`, fleetID)
}

func (s pgLiveryLinks) List(ctx context.Context) ([]model.LiveryOSLink, error) {
	rows, err := s.p.db.QueryContext(ctx, `SELECT doc FROM liveryos_links ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.LiveryOSLink{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var l model.LiveryOSLink
		if json.Unmarshal(raw, &l) == nil {
			out = append(out, l)
		}
	}
	return out, rows.Err()
}

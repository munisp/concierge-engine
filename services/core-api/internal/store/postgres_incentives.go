//go:build pg

package store

import (
	"context"
	"database/sql"
	"strings"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (p *postgres) Incentives() IncentiveStore { return pgIncentives{p} }

type pgIncentives struct{ p *postgres }

func (s pgIncentives) exec(ctx context.Context, tenantID, q string, args ...any) (int64, error) {
	return pgFleet{s.p}.exec(ctx, tenantID, q, args...)
}

func (s pgIncentives) PutTarget(ctx context.Context, t *model.PartnerTarget) error {
	var base any
	if t.BaselineMinor != nil {
		base = *t.BaselineMinor
	}
	_, err := s.exec(ctx, t.TenantID, `INSERT INTO partner_targets (tenant_id, partner_id, period, target_minor, baseline_minor, currency, note, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (tenant_id, partner_id, period) DO UPDATE SET target_minor=EXCLUDED.target_minor,
		baseline_minor=EXCLUDED.baseline_minor, currency=EXCLUDED.currency, note=EXCLUDED.note, updated_at=EXCLUDED.updated_at`,
		t.TenantID, t.PartnerID, t.Period, t.TargetMinor, base, t.Currency, t.Note, t.UpdatedAt)
	return err
}

func (s pgIncentives) DeleteTarget(ctx context.Context, tenantID, partnerID, period string) error {
	n, err := s.exec(ctx, tenantID, `DELETE FROM partner_targets WHERE tenant_id=$1 AND partner_id=$2 AND period=$3`, tenantID, partnerID, period)
	if err == nil && n == 0 {
		return httpx.ErrNotFound
	}
	return err
}

func (s pgIncentives) Targets(ctx context.Context, tenantID, period string) ([]model.PartnerTarget, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT tenant_id, partner_id, period, target_minor, baseline_minor, currency, note, updated_at
		FROM partner_targets WHERE tenant_id=$1 AND ($2 = '' OR period=$2) ORDER BY period, partner_id`, tenantID, period)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.PartnerTarget{}
	for rows.Next() {
		var t model.PartnerTarget
		var base sql.NullInt64
		if err := rows.Scan(&t.TenantID, &t.PartnerID, &t.Period, &t.TargetMinor, &base, &t.Currency, &t.Note, &t.UpdatedAt); err != nil {
			return nil, err
		}
		if base.Valid {
			v := base.Int64
			t.BaselineMinor = &v
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

const awardCols = `id, tenant_id, partner_id, period, tier, actual_minor, baseline_minor, growth_pct, credit_minor, currency, folio_id, status, created_by, created_at, applied_at`

func (s pgIncentives) AddAward(ctx context.Context, a *model.IncentiveAward) error {
	_, err := s.exec(ctx, a.TenantID, `INSERT INTO incentive_awards (`+awardCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		a.ID, a.TenantID, a.PartnerID, a.Period, a.Tier, a.ActualMinor, a.BaselineMinor, a.GrowthPct, a.CreditMinor, a.Currency,
		a.FolioID, a.Status, a.CreatedBy, a.CreatedAt, nullTime(a.AppliedAt))
	if err != nil && strings.Contains(err.Error(), "23505") {
		return httpx.ErrConflict
	}
	return err
}

func (s pgIncentives) UpdateAward(ctx context.Context, a *model.IncentiveAward) error {
	n, err := s.exec(ctx, a.TenantID, `UPDATE incentive_awards SET folio_id=$3, status=$4, applied_at=$5 WHERE tenant_id=$1 AND id=$2`,
		a.TenantID, a.ID, a.FolioID, a.Status, nullTime(a.AppliedAt))
	if err == nil && n == 0 {
		return httpx.ErrNotFound
	}
	return err
}

func (s pgIncentives) Awards(ctx context.Context, tenantID, period string) ([]model.IncentiveAward, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT `+awardCols+` FROM incentive_awards WHERE tenant_id=$1 AND ($2 = '' OR period=$2) ORDER BY created_at, id`, tenantID, period)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.IncentiveAward{}
	for rows.Next() {
		var a model.IncentiveAward
		var applied sql.NullTime
		if err := rows.Scan(&a.ID, &a.TenantID, &a.PartnerID, &a.Period, &a.Tier, &a.ActualMinor, &a.BaselineMinor, &a.GrowthPct,
			&a.CreditMinor, &a.Currency, &a.FolioID, &a.Status, &a.CreatedBy, &a.CreatedAt, &applied); err != nil {
			return nil, err
		}
		a.AppliedAt = applied.Time
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

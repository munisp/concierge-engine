//go:build pg

package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (p *postgres) Money() MoneyStore       { return pgMoney{p} }
func (p *postgres) Settings() SettingsStore { return pgSettings{p} }

type pgMoney struct{ p *postgres }

var moneyIDRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func isUUID(s string) bool { return moneyIDRe.MatchString(s) }

const moneyCols = `id, tenant_id, booking_id, side, category, quantity, unit_minor, amount_minor, currency, note, on_statement, created_by, created_at`

func scanMoney(sc interface{ Scan(...any) error }) (model.MoneyEntry, error) {
	var e model.MoneyEntry
	err := sc.Scan(&e.ID, &e.TenantID, &e.BookingID, &e.Side, &e.Category, &e.Quantity, &e.UnitMinor, &e.AmountMinor,
		&e.Currency, &e.Note, &e.OnStatement, &e.CreatedBy, &e.CreatedAt)
	return e, err
}

func (s pgMoney) Add(ctx context.Context, e *model.MoneyEntry) error {
	tx, err := s.p.tenantTx(ctx, e.TenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO booking_money (`+moneyCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		ON CONFLICT (tenant_id, id) DO NOTHING`,
		e.ID, e.TenantID, e.BookingID, e.Side, e.Category, e.Quantity, e.UnitMinor, e.AmountMinor, e.Currency, e.Note,
		e.OnStatement, e.CreatedBy, e.CreatedAt)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrConflict
	}
	return tx.Commit()
}

func (s pgMoney) List(ctx context.Context, tenantID, bookingID string) ([]model.MoneyEntry, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	q := `SELECT ` + moneyCols + ` FROM booking_money WHERE tenant_id=$1`
	args := []any{tenantID}
	if bookingID != "" {
		q += ` AND booking_id=$2`
		args = append(args, bookingID)
	}
	rows, err := tx.QueryContext(ctx, q+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.MoneyEntry{}
	for rows.Next() {
		e, err := scanMoney(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (s pgMoney) Get(ctx context.Context, tenantID, id string) (*model.MoneyEntry, error) {
	if !isUUID(id) {
		return nil, httpx.ErrNotFound
	}
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	e, err := scanMoney(tx.QueryRowContext(ctx, `SELECT `+moneyCols+` FROM booking_money WHERE tenant_id=$1 AND id=$2`, tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &e, tx.Commit()
}

func (s pgMoney) Delete(ctx context.Context, tenantID, id string) error {
	if !isUUID(id) {
		return httpx.ErrNotFound
	}
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM booking_money WHERE tenant_id=$1 AND id=$2`, tenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	return tx.Commit()
}

type pgSettings struct{ p *postgres }

func (s pgSettings) Get(ctx context.Context, tenantID, name string) ([]byte, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT settings FROM tenant_settings WHERE tenant_id=$1 AND name=$2`, tenantID, name).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return raw, tx.Commit()
}

func (s pgSettings) Put(ctx context.Context, tenantID, name string, raw []byte) error {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO tenant_settings (tenant_id, name, settings, updated_at) VALUES ($1,$2,$3,now())
		ON CONFLICT (tenant_id, name) DO UPDATE SET settings = EXCLUDED.settings, updated_at = now()`, tenantID, name, string(raw)); err != nil {
		return err
	}
	return tx.Commit()
}

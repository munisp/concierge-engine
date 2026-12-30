//go:build pg

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (p *postgres) Notices() NoticeStore { return pgNotices{p} }

type pgNotices struct{ p *postgres }

func (s pgNotices) GetSettings(ctx context.Context, tenantID string) (*model.NoticeSettings, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT settings FROM notice_settings WHERE tenant_id=$1`, tenantID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var out model.NoticeSettings
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	out.TenantID = tenantID
	return &out, tx.Commit()
}

func (s pgNotices) PutSettings(ctx context.Context, n *model.NoticeSettings) error {
	raw, err := json.Marshal(n)
	if err != nil {
		return err
	}
	tx, err := s.p.tenantTx(ctx, n.TenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO notice_settings (tenant_id, settings, updated_at) VALUES ($1,$2,$3)
		ON CONFLICT (tenant_id) DO UPDATE SET settings = EXCLUDED.settings, updated_at = EXCLUDED.updated_at`,
		n.TenantID, string(raw), n.UpdatedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func (s pgNotices) Record(ctx context.Context, n *model.BookingNotice) error {
	rec, _ := json.Marshal(n.Recipients)
	tx, err := s.p.tenantTx(ctx, n.TenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO booking_notices (tenant_id, booking_id, key, kind, lang, recipients, status, subject, sent_at, external_ref)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT (tenant_id, booking_id, key) DO NOTHING`,
		n.TenantID, n.BookingID, n.Key, n.Kind, n.Lang, string(rec), n.Status, n.Subject, n.SentAt, n.ExternalRef)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return httpx.ErrConflict
	}
	return tx.Commit()
}

func (s pgNotices) ForBooking(ctx context.Context, tenantID, bookingID string) ([]model.BookingNotice, error) {
	return s.query(ctx, tenantID, `WHERE tenant_id=$1 AND booking_id=$2 ORDER BY sent_at`, bookingID)
}

func (s pgNotices) Recent(ctx context.Context, tenantID string, since time.Time, limit int) ([]model.BookingNotice, error) {
	if limit <= 0 {
		limit = 500
	}
	return s.query(ctx, tenantID, `WHERE tenant_id=$1 AND sent_at >= $2 ORDER BY sent_at DESC LIMIT `+strconv.Itoa(limit), since)
}

func (s pgNotices) query(ctx context.Context, tenantID, where string, arg any) ([]model.BookingNotice, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT tenant_id, booking_id, key, kind, lang, recipients, status, subject, sent_at, external_ref
		FROM booking_notices `+where, tenantID, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.BookingNotice{}
	for rows.Next() {
		var n model.BookingNotice
		var rec []byte
		if err := rows.Scan(&n.TenantID, &n.BookingID, &n.Key, &n.Kind, &n.Lang, &rec, &n.Status, &n.Subject, &n.SentAt, &n.ExternalRef); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(rec, &n.Recipients)
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (s pgNotices) Has(ctx context.Context, tenantID, bookingID, key string) (bool, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM booking_notices WHERE tenant_id=$1 AND booking_id=$2 AND key=$3`,
		tenantID, bookingID, key).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, tx.Commit()
}

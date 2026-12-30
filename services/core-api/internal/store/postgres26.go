//go:build pg

package store

// Phase 66: Postgres bill-to-desk folio store — upsert keyed by
// (tenant, partner, period, currency), RLS via tenantTx.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// nullTime maps a zero time to NULL for nullable timestamptz columns.
func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

func (p *postgres) Folios() FolioStore { return pgFolios{p} }

type pgFolios struct{ p *postgres }

// AccrueLine appends one booking's charge to the OPEN folio, creating the
// folio on first use. The booking-once guarantee is enforced in Go against
// the row the upsert returns (jsonb lines carry booking_id).
func (s pgFolios) AccrueLine(ctx context.Context, f *model.Folio, line model.FolioLine) (bool, error) {
	tx, err := s.p.tenantTx(ctx, f.TenantID)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	lineJSON, err := json.Marshal(line)
	if err != nil {
		return false, err
	}
	// Upsert the OPEN folio shell, then read its lines to decide idempotency.
	var existing []byte
	var alreadyIssued bool
	err = tx.QueryRowContext(ctx,
		`INSERT INTO partner_folios (id, tenant_id, partner_id, period, currency, state, total_minor, lines, created_at)
		 VALUES ($1,$2,$3,$4,$5,'OPEN',0,'[]',$6)
		 ON CONFLICT (tenant_id, partner_id, period, currency)
		 DO UPDATE SET id = partner_folios.id
		 RETURNING lines, state <> 'OPEN'`,
		f.ID, f.TenantID, f.PartnerID, f.Period, f.Currency, f.CreatedAt).Scan(&existing, &alreadyIssued)
	if err != nil {
		return false, err
	}
	if alreadyIssued {
		return false, httpx.ErrConflict // never accrue onto an issued/settled folio
	}
	var lines []model.FolioLine
	if err := json.Unmarshal(existing, &lines); err != nil {
		return false, err
	}
	for _, l := range lines {
		if l.BookingID == line.BookingID {
			return false, tx.Commit() // idempotent replay — one booking bills once
		}
	}
	created := len(lines) == 0
	if _, err := tx.ExecContext(ctx,
		`UPDATE partner_folios
		 SET lines = lines || $5::jsonb, total_minor = total_minor + $4
		 WHERE tenant_id=$1 AND partner_id=$2 AND period=$3 AND currency=$6`,
		f.TenantID, f.PartnerID, f.Period, line.AmountMinor, string(lineJSON), f.Currency); err != nil {
		return false, err
	}
	return created, tx.Commit()
}

func scanFolio(row interface{ Scan(...any) error }) (*model.Folio, error) {
	var f model.Folio
	var lines, reminders, payments, deliveries, credits, disputes []byte
	var issuedAt, settledAt *time.Time
	err := row.Scan(&f.ID, &f.TenantID, &f.PartnerID, &f.Period, &f.Currency,
		&f.State, &f.TotalMinor, &lines, &f.CreatedAt, &issuedAt, &settledAt, &reminders, &payments, &deliveries, &credits, &disputes)
	if err != nil {
		return nil, notFound(err)
	}
	_ = json.Unmarshal(lines, &f.Lines)
	_ = json.Unmarshal(reminders, &f.Reminders)
	_ = json.Unmarshal(payments, &f.Payments)
	_ = json.Unmarshal(deliveries, &f.Deliveries)
	_ = json.Unmarshal(credits, &f.Credits)
	_ = json.Unmarshal(disputes, &f.Disputes)
	f.Disputed = f.OpenDispute() != nil
	if issuedAt != nil {
		f.IssuedAt = *issuedAt
	}
	if settledAt != nil {
		f.SettledAt = *settledAt
	}
	return &f, nil
}

const folioCols = `id, tenant_id, partner_id, period, currency, state, total_minor, lines, created_at, issued_at, settled_at, reminders, payments, deliveries, credits, disputes`

func (s pgFolios) ListForPartner(ctx context.Context, tenantID, partnerID string) ([]model.Folio, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx,
		`SELECT `+folioCols+` FROM partner_folios WHERE tenant_id=$1 AND partner_id=$2
		 ORDER BY period DESC, currency`, tenantID, partnerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Folio{}
	for rows.Next() {
		f, err := scanFolio(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (s pgFolios) Get(ctx context.Context, tenantID, id string) (*model.Folio, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	f, err := scanFolio(tx.QueryRowContext(ctx,
		`SELECT `+folioCols+` FROM partner_folios WHERE tenant_id=$1 AND id=$2`, tenantID, id))
	if err != nil {
		return nil, err
	}
	return f, tx.Commit()
}

// ListIssued (Phase 67): the tenant's unpaid statements, oldest first —
// the dunning sweeper's working set.
func (s pgFolios) ListIssued(ctx context.Context, tenantID string) ([]model.Folio, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx,
		`SELECT `+folioCols+` FROM partner_folios WHERE tenant_id=$1 AND state='ISSUED'
		 ORDER BY issued_at`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Folio{}
	for rows.Next() {
		f, err := scanFolio(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (s pgFolios) Update(ctx context.Context, f *model.Folio) error {
	tx, err := s.p.tenantTx(ctx, f.TenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := writeFolio(ctx, tx, f); err != nil {
		return err
	}
	return tx.Commit()
}

// writeFolio saves the folio's mutable columns inside tx.
func writeFolio(ctx context.Context, tx *sql.Tx, f *model.Folio) error {
	enc := func(v any) (string, error) { b, err := json.Marshal(v); return string(b), err }
	// jsonb NOT NULL columns — never write NULL
	reminders, payments, deliveries, credits := f.Reminders, f.Payments, f.Deliveries, f.Credits
	if reminders == nil {
		reminders = []model.FolioReminder{}
	}
	if payments == nil {
		payments = []model.FolioPayment{}
	}
	if deliveries == nil {
		deliveries = []model.FolioDelivery{}
	}
	if credits == nil {
		credits = []model.FolioCredit{}
	}
	disputes := f.Disputes
	if disputes == nil {
		disputes = []model.FolioDispute{}
	}
	var js [5]string
	for i, v := range []any{reminders, payments, deliveries, credits, disputes} {
		var err error
		if js[i], err = enc(v); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE partner_folios SET state=$3, total_minor=$4, issued_at=$5, settled_at=$6, reminders=$7, payments=$8, deliveries=$9, credits=$10, disputes=$11
		 WHERE tenant_id=$1 AND id=$2`,
		f.TenantID, f.ID, f.State, f.TotalMinor,
		nullTime(f.IssuedAt), nullTime(f.SettledAt), js[0], js[1], js[2], js[3], js[4])
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	return nil
}

// Mutate: SELECT … FOR UPDATE, fn, write, commit — one transaction, so two
// payments (or a payment and an issue) on one folio cannot interleave.
func (s pgFolios) Mutate(ctx context.Context, tenantID, id string, fn func(f *model.Folio) error) (*model.Folio, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	f, err := scanFolio(tx.QueryRowContext(ctx,
		`SELECT `+folioCols+` FROM partner_folios WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id))
	if err != nil {
		return nil, err
	}
	if err := fn(f); err != nil {
		return nil, err
	}
	if err := writeFolio(ctx, tx, f); err != nil {
		return nil, err
	}
	return f, tx.Commit()
}

func (s pgFolios) SetLineAmount(ctx context.Context, tenantID, folioID, bookingID string, amountMinor int64) error {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	f, err := scanFolio(tx.QueryRowContext(ctx,
		`SELECT `+folioCols+` FROM partner_folios WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, folioID))
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	if f.State != model.FolioOpen {
		return httpx.ErrConflict
	}
	found := false
	setLine(f, bookingID, amountMinor, &found)
	if !found {
		return httpx.ErrNotFound
	}
	lines, err := json.Marshal(f.Lines)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE partner_folios SET lines = $3::jsonb, total_minor = $4 WHERE tenant_id=$1 AND id=$2`,
		tenantID, folioID, string(lines), f.TotalMinor); err != nil {
		return err
	}
	return tx.Commit()
}

func (s pgFolios) appendJSON(ctx context.Context, tenantID, id, col string, v any) error {
	b, err := json.Marshal([]any{v})
	if err != nil {
		return err
	}
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`UPDATE partner_folios SET `+col+` = `+col+` || $3::jsonb WHERE tenant_id=$1 AND id=$2`, tenantID, id, string(b))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	return tx.Commit()
}

func (s pgFolios) AppendReminder(ctx context.Context, tenantID, id string, r model.FolioReminder) error {
	return s.appendJSON(ctx, tenantID, id, "reminders", r)
}

func (s pgFolios) AppendDelivery(ctx context.Context, tenantID, id string, d model.FolioDelivery) error {
	return s.appendJSON(ctx, tenantID, id, "deliveries", d)
}

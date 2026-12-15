//go:build pg

package store

// 0054: one CONFIRMED booking per request.

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"concierge-engine/services/core-api/internal/model"
)

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (s pgBookings) ForRequest(ctx context.Context, tenantID, requestID string) (*model.Booking, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var b model.Booking
	err = tx.QueryRowContext(ctx,
		`SELECT id, tenant_id, request_id, quote_id, state, source_kind, coalesce(source_partner_id::text,''), created_at
		 FROM bookings WHERE request_id=$1 AND state='CONFIRMED' ORDER BY created_at LIMIT 1`, requestID).
		Scan(&b.ID, &b.TenantID, &b.RequestID, &b.QuoteID, &b.State, &b.SourceKind, &b.SourcePartnerID, &b.CreatedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &b, tx.Commit()
}

func (s pgPayments) UnpostedPostings(ctx context.Context, tenantID string, limit int) ([]model.LedgerPosting, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx,
		`SELECT id, tenant_id, coalesce(booking_id::text,''), debit_code, credit_code, amount_minor, currency,
		        coalesce(tb_transfer_id,''), idempotency_key, created_at
		   FROM ledger_postings WHERE coalesce(tb_transfer_id,'') = '' ORDER BY created_at LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.LedgerPosting{}
	for rows.Next() {
		var lp model.LedgerPosting
		if err := rows.Scan(&lp.ID, &lp.TenantID, &lp.BookingID, &lp.DebitCode, &lp.CreditCode,
			&lp.AmountMinor, &lp.Currency, &lp.TBTransferID, &lp.IdempotencyKey, &lp.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, lp)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (s pgPayments) SetTBTransferID(ctx context.Context, tenantID, id, transferID string) error {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`UPDATE ledger_postings SET tb_transfer_id=$2 WHERE id=$1 AND coalesce(tb_transfer_id,'')=''`, id, transferID); err != nil {
		return err
	}
	return tx.Commit()
}

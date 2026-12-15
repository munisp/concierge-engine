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

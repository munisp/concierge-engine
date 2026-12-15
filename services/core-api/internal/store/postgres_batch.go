//go:build pg

package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"concierge-engine/services/core-api/internal/model"
)

// Batch reads for list views (partner Rides list, 2026-12-15): one query per
// table for a page of requests, instead of one per row. RLS scopes the tenant.

func (s pgQuotes) ForRequests(ctx context.Context, tenantID string, requestIDs []string) ([]model.Quote, error) {
	out := []model.Quote{}
	if len(requestIDs) == 0 {
		return out, nil
	}
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx,
		`SELECT `+quoteCols+` FROM quotes WHERE request_id = ANY($1::uuid[]) ORDER BY request_id, version`, requestIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		q, err := s.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *q)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (s pgBookings) ForRequests(ctx context.Context, tenantID string, requestIDs []string) ([]model.Booking, error) {
	out := []model.Booking{}
	if len(requestIDs) == 0 {
		return out, nil
	}
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx,
		`SELECT id, tenant_id, request_id, quote_id, state, source_kind, coalesce(source_partner_id::text,''), created_at
		 FROM bookings WHERE request_id = ANY($1::uuid[]) ORDER BY created_at`, requestIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b model.Booking
		if err := rows.Scan(&b.ID, &b.TenantID, &b.RequestID, &b.QuoteID, &b.State,
			&b.SourceKind, &b.SourcePartnerID, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (s pgDispatch) AssignmentsForBookings(ctx context.Context, tenantID string, bookingIDs []string) ([]model.Assignment, error) {
	out := []model.Assignment{}
	if len(bookingIDs) == 0 {
		return out, nil
	}
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx,
		`SELECT id, tenant_id, booking_id, coalesce(fleet_resource_id::text,''), coalesce(crew_member_id::text,''),
		        coalesce(partner_id::text,''), status, sla_deadline, start_at, end_at, match_score, match_reasons, created_at
		 FROM assignments WHERE booking_id = ANY($1::uuid[]) ORDER BY created_at`, bookingIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a model.Assignment
		var sla, startAt, endAt sql.NullTime
		var reasons []byte
		if err := rows.Scan(&a.ID, &a.TenantID, &a.BookingID, &a.FleetResourceID, &a.CrewMemberID,
			&a.PartnerID, &a.Status, &sla, &startAt, &endAt, &a.MatchScore, &reasons, &a.CreatedAt); err != nil {
			return nil, err
		}
		a.SLADeadline, a.StartAt, a.EndAt = sla.Time, startAt.Time, endAt.Time
		_ = json.Unmarshal(reasons, &a.MatchReasons)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

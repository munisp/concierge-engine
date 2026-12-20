//go:build pg

package store

import (
	"context"
	"database/sql"
	"errors"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (p *postgres) TripAcks() TripAckStore { return pgTripAcks{p} }

type pgTripAcks struct{ p *postgres }

func (s pgTripAcks) Create(ctx context.Context, a *model.TripAck) error {
	tx, err := s.p.tenantTx(ctx, a.TenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO trip_acks (tenant_id, assignment_id, crew_member_id, acknowledged_at, via)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (tenant_id, assignment_id) DO NOTHING`,
		a.TenantID, a.AssignmentID, a.CrewMemberID, a.AcknowledgedAt, a.Via)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrConflict
	}
	return tx.Commit()
}

func (s pgTripAcks) Get(ctx context.Context, tenantID, assignmentID string) (*model.TripAck, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var a model.TripAck
	err = tx.QueryRowContext(ctx, `SELECT tenant_id, assignment_id, crew_member_id, acknowledged_at, via
		FROM trip_acks WHERE tenant_id=$1 AND assignment_id=$2`, tenantID, assignmentID).
		Scan(&a.TenantID, &a.AssignmentID, &a.CrewMemberID, &a.AcknowledgedAt, &a.Via)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, tx.Commit()
}

func (s pgTripAcks) List(ctx context.Context, tenantID string) ([]model.TripAck, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT tenant_id, assignment_id, crew_member_id, acknowledged_at, via
		FROM trip_acks WHERE tenant_id=$1 AND acknowledged_at > now() - interval '90 days'`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.TripAck{}
	for rows.Next() {
		var a model.TripAck
		if err := rows.Scan(&a.TenantID, &a.AssignmentID, &a.CrewMemberID, &a.AcknowledgedAt, &a.Via); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

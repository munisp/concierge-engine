//go:build pg

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (p *postgres) Fleet() FleetStore { return pgFleet{p} }

type pgFleet struct{ p *postgres }

const recordCols = `id, tenant_id, subject_kind, subject_id, kind, title, reference, expires_at, start_at, end_at, downtime, cost_minor, currency, note, created_by, created_at`

func scanRecord(sc interface{ Scan(...any) error }) (model.FleetRecord, error) {
	var r model.FleetRecord
	var exp, st, en sql.NullTime
	err := sc.Scan(&r.ID, &r.TenantID, &r.SubjectKind, &r.SubjectID, &r.Kind, &r.Title, &r.Reference, &exp, &st, &en,
		&r.Downtime, &r.CostMinor, &r.Currency, &r.Note, &r.CreatedBy, &r.CreatedAt)
	r.ExpiresAt, r.StartAt, r.EndAt = exp.Time, st.Time, en.Time
	return r, err
}

func (s pgFleet) exec(ctx context.Context, tenantID, q string, args ...any) (int64, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, tx.Commit()
}

func (s pgFleet) AddRecord(ctx context.Context, r *model.FleetRecord) error {
	_, err := s.exec(ctx, r.TenantID, `INSERT INTO fleet_records (`+recordCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		r.ID, r.TenantID, r.SubjectKind, r.SubjectID, r.Kind, r.Title, r.Reference, nullTime(r.ExpiresAt), nullTime(r.StartAt), nullTime(r.EndAt),
		r.Downtime, r.CostMinor, r.Currency, r.Note, r.CreatedBy, r.CreatedAt)
	return err
}

func (s pgFleet) Records(ctx context.Context, tenantID, subjectKind, subjectID string) ([]model.FleetRecord, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT `+recordCols+` FROM fleet_records WHERE tenant_id=$1
		AND ($2 = '' OR subject_kind=$2) AND ($3 = '' OR subject_id=$3) ORDER BY created_at, id`, tenantID, subjectKind, subjectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.FleetRecord{}
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (s pgFleet) GetRecord(ctx context.Context, tenantID, id string) (*model.FleetRecord, error) {
	if !isUUID(id) {
		return nil, httpx.ErrNotFound
	}
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := scanRecord(tx.QueryRowContext(ctx, `SELECT `+recordCols+` FROM fleet_records WHERE tenant_id=$1 AND id=$2`, tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, tx.Commit()
}

func (s pgFleet) DeleteRecord(ctx context.Context, tenantID, id string) error {
	if !isUUID(id) {
		return httpx.ErrNotFound
	}
	n, err := s.exec(ctx, tenantID, `DELETE FROM fleet_records WHERE tenant_id=$1 AND id=$2`, tenantID, id)
	if err == nil && n == 0 {
		return httpx.ErrNotFound
	}
	return err
}

func (s pgFleet) AddShift(ctx context.Context, sh *model.Shift) error {
	_, err := s.exec(ctx, sh.TenantID, `INSERT INTO crew_shifts (id, tenant_id, crew_id, kind, start_at, end_at, note, created_by, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, sh.ID, sh.TenantID, sh.CrewID, sh.Kind, sh.StartAt, sh.EndAt, sh.Note, sh.CreatedBy, sh.CreatedAt)
	return err
}

func (s pgFleet) Shifts(ctx context.Context, tenantID, crewID string, from, to time.Time) ([]model.Shift, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id, tenant_id, crew_id, kind, start_at, end_at, note, created_by, created_at FROM crew_shifts
		WHERE tenant_id=$1 AND ($2 = '' OR crew_id=$2) AND ($3::timestamptz IS NULL OR end_at > $3) AND ($4::timestamptz IS NULL OR start_at < $4)
		ORDER BY start_at, id`, tenantID, crewID, nullTime(from), nullTime(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Shift{}
	for rows.Next() {
		var sh model.Shift
		if err := rows.Scan(&sh.ID, &sh.TenantID, &sh.CrewID, &sh.Kind, &sh.StartAt, &sh.EndAt, &sh.Note, &sh.CreatedBy, &sh.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (s pgFleet) DeleteShift(ctx context.Context, tenantID, id string) error {
	if !isUUID(id) {
		return httpx.ErrNotFound
	}
	n, err := s.exec(ctx, tenantID, `DELETE FROM crew_shifts WHERE tenant_id=$1 AND id=$2`, tenantID, id)
	if err == nil && n == 0 {
		return httpx.ErrNotFound
	}
	return err
}

func (s pgFleet) AddLog(ctx context.Context, e *model.TripLogEntry) error {
	_, err := s.exec(ctx, e.TenantID, `INSERT INTO trip_log (id, tenant_id, assignment_id, kind, value, note, by_whom, at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		e.ID, e.TenantID, e.AssignmentID, e.Kind, e.Value, e.Note, e.By, e.At)
	return err
}

func (s pgFleet) Log(ctx context.Context, tenantID string, assignmentIDs []string) ([]model.TripLogEntry, error) {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	q := `SELECT id, tenant_id, assignment_id, kind, value, note, by_whom, at FROM trip_log WHERE tenant_id=$1`
	args := []any{tenantID}
	if assignmentIDs != nil {
		if len(assignmentIDs) == 0 {
			return []model.TripLogEntry{}, nil
		}
		q += ` AND assignment_id = ANY($2::text[])`
		args = append(args, assignmentIDs)
	}
	rows, err := tx.QueryContext(ctx, q+` ORDER BY at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.TripLogEntry{}
	for rows.Next() {
		var e model.TripLogEntry
		if err := rows.Scan(&e.ID, &e.TenantID, &e.AssignmentID, &e.Kind, &e.Value, &e.Note, &e.By, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

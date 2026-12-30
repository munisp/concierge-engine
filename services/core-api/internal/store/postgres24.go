//go:build pg

package store

import (
	"context"
	"encoding/json"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// Phase 63: demand-channel listings. RLS scopes the tenant inside
// tenantTx; the partial index service_requests_source_partner_idx covers
// this exact shape. Source columns ride along on every request read.
func (s pgRequests) ForSource(ctx context.Context, tenantID, partnerID string, limit int) ([]model.ServiceRequest, error) {
	return s.listWhere(ctx, tenantID, `source_partner_id = $1`, partnerID, limit)
}

// InStates lists requests in any of the given states (audit BUG-01 queue).
func (s pgRequests) InStates(ctx context.Context, tenantID string, states []model.RequestState, limit int) ([]model.ServiceRequest, error) {
	ss := make([]string, len(states))
	for i, st := range states {
		ss[i] = string(st)
	}
	return s.listWhere(ctx, tenantID, `state = ANY($1::text[])`, ss, limit)
}

// ByIDs: the given requests and their items in two queries.
func (s pgRequests) ByIDs(ctx context.Context, tenantID string, ids []string) ([]model.ServiceRequest, error) {
	if len(ids) == 0 {
		return []model.ServiceRequest{}, nil
	}
	return s.listWhere(ctx, tenantID, `id = ANY($1::uuid[])`, ids, len(ids))
}

// listWhere: requests matching one condition on $1, newest first, items
// loaded in a single extra query.
func (s pgRequests) listWhere(ctx context.Context, tenantID, where string, arg any, limit int) ([]model.ServiceRequest, error) {
	if limit <= 0 {
		limit = 50
	}
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx,
		`SELECT id, tenant_id, client_id, coalesce(conversation_id::text,''), state, version,
		        idempotency_key, source_kind, coalesce(source_partner_id::text,''), created_at, updated_at
		 FROM service_requests WHERE `+where+`
		 ORDER BY created_at DESC LIMIT $2`, arg, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ServiceRequest{}
	for rows.Next() {
		var r model.ServiceRequest
		if err := rows.Scan(&r.ID, &r.TenantID, &r.ClientID, &r.ConversationID, &r.State,
			&r.Version, &r.IdempotencyKey, &r.SourceKind, &r.SourcePartnerID,
			&r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// The trip lives on the items: load them all in one query rather than a
	// Get per request (the partner Rides list read 100 requests one by one).
	if len(out) > 0 {
		ids := make([]string, len(out))
		at := make(map[string]int, len(out))
		for i, r := range out {
			ids[i], at[r.ID] = r.ID, i
		}
		items, err := tx.QueryContext(ctx,
			`SELECT request_id::text, payload FROM service_items WHERE request_id = ANY($1::uuid[])`, ids) // no ORDER BY, like Get: items keep insertion order
		if err != nil {
			return nil, err
		}
		defer items.Close()
		for items.Next() {
			var rid string
			var payload []byte
			if err := items.Scan(&rid, &payload); err != nil {
				return nil, err
			}
			var item model.ServiceItem
			if err := json.Unmarshal(payload, &item); err != nil {
				return nil, err
			}
			if i, ok := at[rid]; ok {
				out[i].Items = append(out[i].Items, item)
			}
		}
		if err := items.Err(); err != nil {
			return nil, err
		}
	}
	return out, tx.Commit()
}

// SetSource reattributes a booking's demand channel (Phase 64). RLS
// scopes the row to the tenant; empty partner clears back to direct.
func (s pgBookings) SetSource(ctx context.Context, tenantID, id, kind, partnerID string) error {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE bookings SET source_kind=$2, source_partner_id=nullif($3,'')::uuid WHERE id=$1`,
		id, kind, partnerID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	return tx.Commit()
}

// Since (DDPortugal KPI-02): requests created at or after from, newest first.
func (s pgRequests) Since(ctx context.Context, tenantID string, from time.Time, limit int) ([]model.ServiceRequest, error) {
	return s.listWhere(ctx, tenantID, `created_at >= $1`, from, limit)
}

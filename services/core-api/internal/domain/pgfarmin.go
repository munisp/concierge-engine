package domain

// Postgres FarmInRecordStore (Phase 75, db/migrations/0049_phase75.sql).
// Lives in domain (not store) because the record type is domain's; the
// handle is a plain *sql.DB from main. INSERT is ON CONFLICT DO NOTHING
// on the (tenant, request, item) unique key — replay-safe by schema.

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type PgFarmInRecordStore struct {
	db *sql.DB
}

func NewPgFarmInRecordStore(db *sql.DB) (*PgFarmInRecordStore, error) {
	if db == nil {
		return nil, errors.New("farmin: pg record store needs a db handle")
	}
	return &PgFarmInRecordStore{db: db}, nil
}

func (s *PgFarmInRecordStore) GetFarmInRecord(tenantID, requestID, itemID string) (*FarmInRecord, bool) {
	var r FarmInRecord
	err := s.db.QueryRowContext(context.Background(),
		`SELECT id, tenant_id, request_id, item_id, quote_id, booking_id,
		        amount_minor, currency, created_at
		 FROM farm_in_records
		 WHERE tenant_id = $1 AND request_id = $2 AND item_id = $3`,
		tenantID, requestID, itemID).
		Scan(&r.ID, &r.TenantID, &r.RequestID, &r.ItemID, &r.QuoteID,
			&r.BookingID, &r.AmountMinor, &r.Currency, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false
	}
	if err != nil {
		return nil, false
	}
	return &r, true
}

func (s *PgFarmInRecordStore) PutFarmInRecord(rec *FarmInRecord) error {
	_, err := s.db.ExecContext(context.Background(),
		`INSERT INTO farm_in_records
		   (id, tenant_id, request_id, item_id, quote_id, booking_id,
		    amount_minor, currency, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		 ON CONFLICT (tenant_id, request_id, item_id) DO NOTHING`,
		rec.ID, rec.TenantID, rec.RequestID, rec.ItemID, rec.QuoteID,
		rec.BookingID, rec.AmountMinor, rec.Currency,
		rec.CreatedAt.UTC().Format(time.RFC3339Nano))
	return err
}

func (s *PgFarmInRecordStore) FarmInRecords(tenantID, requestID string) []*FarmInRecord {
	rows, err := s.db.QueryContext(context.Background(),
		`SELECT id, tenant_id, request_id, item_id, quote_id, booking_id,
		        amount_minor, currency, created_at
		 FROM farm_in_records
		 WHERE tenant_id = $1 AND request_id = $2 ORDER BY id`,
		tenantID, requestID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*FarmInRecord
	for rows.Next() {
		var r FarmInRecord
		if err := rows.Scan(&r.ID, &r.TenantID, &r.RequestID, &r.ItemID,
			&r.QuoteID, &r.BookingID, &r.AmountMinor, &r.Currency,
			&r.CreatedAt); err == nil {
			out = append(out, &r)
		}
	}
	return out
}

// FarmInRecordByBooking finds the CE record for a LiveryOS booking id —
// how a reverse-seam event (incident on a farmed-in ride) finds its CE
// business. Booking ids are LiveryOS-unique, so at most one row matches.
func (s *PgFarmInRecordStore) FarmInRecordByBooking(bookingID string) (*FarmInRecord, bool) {
	var r FarmInRecord
	err := s.db.QueryRowContext(context.Background(),
		`SELECT id, tenant_id, request_id, item_id, quote_id, booking_id,
		        amount_minor, currency, created_at
		 FROM farm_in_records WHERE booking_id = $1 LIMIT 1`, bookingID).
		Scan(&r.ID, &r.TenantID, &r.RequestID, &r.ItemID, &r.QuoteID,
			&r.BookingID, &r.AmountMinor, &r.Currency, &r.CreatedAt)
	if err != nil {
		return nil, false
	}
	return &r, true
}

// FarmInRecordsForRequests: every record on these requests, one query (list
// views; GetFarmInRecord per row cost the partner Rides list a query per ride).
func (s *PgFarmInRecordStore) FarmInRecordsForRequests(tenantID string, requestIDs []string) []*FarmInRecord {
	if len(requestIDs) == 0 {
		return nil
	}
	rows, err := s.db.QueryContext(context.Background(),
		`SELECT id, tenant_id, request_id, item_id, quote_id, booking_id,
		        amount_minor, currency, created_at
		 FROM farm_in_records
		 WHERE tenant_id = $1 AND request_id = ANY($2::text[])`,
		tenantID, requestIDs)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*FarmInRecord
	for rows.Next() {
		var r FarmInRecord
		if err := rows.Scan(&r.ID, &r.TenantID, &r.RequestID, &r.ItemID,
			&r.QuoteID, &r.BookingID, &r.AmountMinor, &r.Currency,
			&r.CreatedAt); err == nil {
			out = append(out, &r)
		}
	}
	return out
}

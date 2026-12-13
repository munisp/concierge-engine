package partnerbridge

// Postgres durability for the seam (Phase 75): SeenStore +
// ProjectionStore backed by db/migrations/0049_phase75.sql. The map
// stores stay for dev/tests; production wires these so a restart neither
// reprocesses deliveries nor loses farmed-in state. The projector's
// same-fact-replay discipline makes both safe under races: INSERT .. ON
// CONFLICT mirrors exactly what the in-memory versions guarantee.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// PostgresSeenStore dedupes event ids in Postgres.
type PostgresSeenStore struct {
	db  *sql.DB
	now func() time.Time
}

func NewPostgresSeenStore(db *sql.DB) (*PostgresSeenStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: seen store needs a db handle", ErrNotConfigured)
	}
	return &PostgresSeenStore{db: db, now: func() time.Time { return time.Now().UTC() }}, nil
}

// Forget deletes the mark (best effort: on a db error the redelivery is
// acked as a duplicate, the pre-existing behaviour).
func (s *PostgresSeenStore) Forget(eventID string) {
	_, _ = s.db.ExecContext(context.Background(),
		`DELETE FROM liveryos_seen_events WHERE event_id = $1`, eventID)
}

// SeenAndMark inserts; a conflict means the id was already seen.
func (s *PostgresSeenStore) SeenAndMark(eventID string) bool {
	res, err := s.db.ExecContext(context.Background(),
		`INSERT INTO liveryos_seen_events (event_id, first_seen_at)
		 VALUES ($1, $2) ON CONFLICT (event_id) DO NOTHING`, eventID, s.now())
	if err != nil {
		// fail CLOSED toward "seen": a transient db error must not cause
		// double processing; the outbox redelivers and we retry the insert.
		return true
	}
	n, _ := res.RowsAffected()
	return n == 0
}

// PostgresProjectionStore persists farm-in projections.
type PostgresProjectionStore struct {
	db *sql.DB
}

func NewPostgresProjectionStore(db *sql.DB) (*PostgresProjectionStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: projection store needs a db handle", ErrNotConfigured)
	}
	return &PostgresProjectionStore{db: db}, nil
}

func (s *PostgresProjectionStore) GetFarmIn(bookingID string) (*FarmInProjection, bool) {
	var p FarmInProjection
	err := s.db.QueryRowContext(context.Background(),
		`SELECT booking_id, tenant, quote_id, amount_minor, currency,
		        driver_id, vehicle_plate, invoice_id, status
		 FROM liveryos_farm_ins WHERE booking_id = $1`, bookingID).
		Scan(&p.BookingID, &p.Tenant, &p.QuoteID, &p.AmountMinor, &p.Currency,
			&p.DriverID, &p.VehiclePlate, &p.InvoiceID, &p.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false
	}
	if err != nil {
		return nil, false
	}
	return &p, true
}

func (s *PostgresProjectionStore) PutFarmIn(p *FarmInProjection) {
	_, _ = s.db.ExecContext(context.Background(),
		`INSERT INTO liveryos_farm_ins
		   (booking_id, tenant, quote_id, amount_minor, currency,
		    driver_id, vehicle_plate, invoice_id, status, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,now())
		 ON CONFLICT (booking_id) DO UPDATE SET
		   driver_id = EXCLUDED.driver_id,
		   vehicle_plate = EXCLUDED.vehicle_plate,
		   invoice_id = EXCLUDED.invoice_id,
		   status = EXCLUDED.status,
		   updated_at = now()`,
		p.BookingID, p.Tenant, p.QuoteID, p.AmountMinor, p.Currency,
		p.DriverID, p.VehiclePlate, p.InvoiceID, string(p.Status))
}

func (s *PostgresProjectionStore) GetStatement(id string) (*StatementProjection, bool) {
	var sp StatementProjection
	var nets []byte
	err := s.db.QueryRowContext(context.Background(),
		`SELECT statement_id, tenant, partner_ref, line_count, unpriced_count,
		        nets, markdown
		 FROM liveryos_affiliate_statements WHERE statement_id = $1`, id).
		Scan(&sp.StatementID, &sp.Tenant, &sp.PartnerRef, &sp.LineCount,
			&sp.UnpricedCount, &nets, &sp.Markdown)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false
	}
	if err != nil {
		return nil, false
	}
	sp.Nets = map[string]int64{}
	_ = json.Unmarshal(nets, &sp.Nets)
	return &sp, true
}

func (s *PostgresProjectionStore) PutStatement(sp *StatementProjection) {
	nets, _ := json.Marshal(sp.Nets)
	_, _ = s.db.ExecContext(context.Background(),
		`INSERT INTO liveryos_affiliate_statements
		   (statement_id, tenant, partner_ref, line_count, unpriced_count,
		    nets, markdown, received_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,now())
		 ON CONFLICT (statement_id) DO NOTHING`,
		sp.StatementID, sp.Tenant, sp.PartnerRef, sp.LineCount,
		sp.UnpricedCount, nets, sp.Markdown)
}

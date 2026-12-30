//go:build pg

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (p *postgres) Experiences() ExperienceStore { return pgExperiences{p} }

type pgExperiences struct{ p *postgres }

// one runs fn in the tenant's transaction and commits.
func (s pgExperiences) one(ctx context.Context, tenantID string, fn func(*sql.Tx) error) error {
	tx, err := s.p.tenantTx(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func docs[T any](rows *sql.Rows, err error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func docOne[T any](tx *sql.Tx, ctx context.Context, q string, args ...any) (*T, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, q, args...).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, httpx.ErrNotFound
		}
		return nil, err
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

func (s pgExperiences) PutTerms(ctx context.Context, t *model.SupplierTerms) error {
	raw, _ := json.Marshal(t)
	return s.one(ctx, t.TenantID, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO supplier_terms (tenant_id, partner_id, doc, updated_at) VALUES ($1,$2,$3,$4)
			ON CONFLICT (tenant_id, partner_id) DO UPDATE SET doc=EXCLUDED.doc, updated_at=EXCLUDED.updated_at`, t.TenantID, t.PartnerID, string(raw), t.UpdatedAt)
		return err
	})
}

func (s pgExperiences) Terms(ctx context.Context, tenantID, partnerID string) (out *model.SupplierTerms, err error) {
	err = s.one(ctx, tenantID, func(tx *sql.Tx) error {
		out, err = docOne[model.SupplierTerms](tx, ctx, `SELECT doc FROM supplier_terms WHERE tenant_id=$1 AND partner_id=$2`, tenantID, partnerID)
		return err
	})
	return out, err
}

func (s pgExperiences) ListTerms(ctx context.Context, tenantID string) (out []model.SupplierTerms, err error) {
	err = s.one(ctx, tenantID, func(tx *sql.Tx) error {
		out, err = docs[model.SupplierTerms](tx.QueryContext(ctx, `SELECT doc FROM supplier_terms WHERE tenant_id=$1`, tenantID))
		return err
	})
	return out, err
}

func (s pgExperiences) Put(ctx context.Context, e *model.Experience) error {
	raw, _ := json.Marshal(e)
	return s.one(ctx, e.TenantID, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO experiences (tenant_id, id, supplier_id, doc, created_at) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (tenant_id, id) DO UPDATE SET supplier_id=EXCLUDED.supplier_id, doc=EXCLUDED.doc`, e.TenantID, e.ID, e.SupplierID, string(raw), e.CreatedAt)
		return err
	})
}

func (s pgExperiences) Get(ctx context.Context, tenantID, id string) (out *model.Experience, err error) {
	err = s.one(ctx, tenantID, func(tx *sql.Tx) error {
		out, err = docOne[model.Experience](tx, ctx, `SELECT doc FROM experiences WHERE tenant_id=$1 AND id=$2`, tenantID, id)
		return err
	})
	return out, err
}

func (s pgExperiences) List(ctx context.Context, tenantID string) (out []model.Experience, err error) {
	err = s.one(ctx, tenantID, func(tx *sql.Tx) error {
		out, err = docs[model.Experience](tx.QueryContext(ctx, `SELECT doc FROM experiences WHERE tenant_id=$1 ORDER BY doc->>'name'`, tenantID))
		return err
	})
	return out, err
}

func nullUUID(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s pgExperiences) AddBooking(ctx context.Context, b *model.ExperienceBooking, capacity int) error {
	raw, _ := json.Marshal(b)
	return s.one(ctx, b.TenantID, func(tx *sql.Tx) error {
		// One start time at a time: the lock makes "count, then insert" safe against a second booker.
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, b.TenantID+"/"+b.ExperienceID+"/"+b.SlotAt.UTC().Format(time.RFC3339)); err != nil {
			return err
		}
		var taken int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(sum(guests),0) FROM experience_bookings
			WHERE tenant_id=$1 AND experience_id=$2 AND slot_at=$3 AND status='BOOKED'`, b.TenantID, b.ExperienceID, b.SlotAt).Scan(&taken); err != nil {
			return err
		}
		if taken+b.Guests > capacity {
			return httpx.ErrConflict
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO experience_bookings (tenant_id, id, experience_id, booking_id, slot_at, guests, status, doc, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, b.TenantID, b.ID, b.ExperienceID, nullUUID(b.BookingID), b.SlotAt, b.Guests, b.Status, string(raw), b.CreatedAt)
		return err
	})
}

func (s pgExperiences) UpdateBooking(ctx context.Context, b *model.ExperienceBooking) error {
	raw, _ := json.Marshal(b)
	return s.one(ctx, b.TenantID, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE experience_bookings SET status=$3, guests=$4, doc=$5 WHERE tenant_id=$1 AND id=$2`,
			b.TenantID, b.ID, b.Status, b.Guests, string(raw))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return httpx.ErrNotFound
		}
		return nil
	})
}

func (s pgExperiences) GetBooking(ctx context.Context, tenantID, id string) (out *model.ExperienceBooking, err error) {
	err = s.one(ctx, tenantID, func(tx *sql.Tx) error {
		out, err = docOne[model.ExperienceBooking](tx, ctx, `SELECT doc FROM experience_bookings WHERE tenant_id=$1 AND id=$2`, tenantID, id)
		return err
	})
	return out, err
}

func (s pgExperiences) ForBooking(ctx context.Context, tenantID, bookingID string) (out []model.ExperienceBooking, err error) {
	err = s.one(ctx, tenantID, func(tx *sql.Tx) error {
		out, err = docs[model.ExperienceBooking](tx.QueryContext(ctx, `SELECT doc FROM experience_bookings WHERE tenant_id=$1 AND booking_id=$2 ORDER BY slot_at`, tenantID, bookingID))
		return err
	})
	return out, err
}

func (s pgExperiences) Taken(ctx context.Context, tenantID, experienceID string, from, to time.Time) (map[int64]int, error) {
	out := map[int64]int{}
	err := s.one(ctx, tenantID, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT slot_at, sum(guests) FROM experience_bookings
			WHERE tenant_id=$1 AND experience_id=$2 AND status='BOOKED' AND slot_at >= $3 AND slot_at < $4 GROUP BY slot_at`, tenantID, experienceID, from, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var at time.Time
			var n int
			if err := rows.Scan(&at, &n); err != nil {
				return err
			}
			out[at.Unix()] = n
		}
		return rows.Err()
	})
	return out, err
}

func (s pgExperiences) Between(ctx context.Context, tenantID string, from, to time.Time) (out []model.ExperienceBooking, err error) {
	err = s.one(ctx, tenantID, func(tx *sql.Tx) error {
		out, err = docs[model.ExperienceBooking](tx.QueryContext(ctx, `SELECT doc FROM experience_bookings WHERE tenant_id=$1 AND slot_at >= $2 AND slot_at < $3 ORDER BY slot_at`, tenantID, from, to))
		return err
	})
	return out, err
}

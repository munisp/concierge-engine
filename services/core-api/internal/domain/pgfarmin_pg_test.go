//go:build pg

// Phase 75: Postgres durability for farm-in records — replay-safe
// (tenant, request, item) unique key and tenant isolation, exercised
// against the real migrated schema. Gate: CE_PG_TEST_DSN (same as the
// store pg suite; CI applies migrations before running).

package domain

import (
	"crypto/rand"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func pgFarmInDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("CE_PG_TEST_DSN")
	if dsn == "" {
		t.Skip("CE_PG_TEST_DSN not set — pg integration tests are opt-in")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestPGFarmInRecords75(t *testing.T) {
	db := pgFarmInDB(t)
	var b [8]byte
	rand.Read(b[:])
	suffix := fmt.Sprintf("%x", b[:])
	bookingID := "bk_pg75_" + suffix

	recs, err := NewPgFarmInRecordStore(db)
	if err != nil {
		t.Fatal(err)
	}
	rec := &FarmInRecord{
		ID: "fi_pg75_" + suffix, TenantID: "t_pg75", RequestID: "sr_pg75_" + suffix,
		ItemID: "it_1", QuoteID: "q_pg75", BookingID: bookingID,
		AmountMinor: 2450, Currency: "EUR", CreatedAt: time.Now().UTC(),
	}
	if err := recs.PutFarmInRecord(rec); err != nil {
		t.Fatal(err)
	}
	// same (tenant, request, item) with a different id must NOT duplicate
	dup := *rec
	dup.ID = "fi_pg75_dup_" + suffix
	if err := recs.PutFarmInRecord(&dup); err != nil {
		t.Fatal(err)
	}
	got, ok := recs.GetFarmInRecord("t_pg75", rec.RequestID, "it_1")
	if !ok || got.ID != rec.ID {
		t.Fatalf("replay must return the original record: %+v ok=%v", got, ok)
	}
	if list := recs.FarmInRecords("t_pg75", rec.RequestID); len(list) != 1 {
		t.Fatalf("unique key let a duplicate through: %d records", len(list))
	}
	if list := recs.FarmInRecords("t_other", rec.RequestID); len(list) != 0 {
		t.Fatal("tenant isolation broken")
	}
}

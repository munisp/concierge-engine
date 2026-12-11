//go:build pg

// Phase 75: Postgres durability for the LiveryOS seam — seen store
// (dedupe survives restart) and projection store (fold survives
// restart). Both are exercised against the real migrated schema;
// "restart" = a fresh store instance on the same database. The
// farm-in record store lives in domain and has its own pg test
// there (importing domain here would create a test import cycle).

package store

import (
	"database/sql"
	"testing"

	"concierge-engine/services/core-api/internal/partnerbridge"
)

func pgDB75(t *testing.T) *sql.DB {
	t.Helper()
	s := pgTestStore(t)
	db, ok := s.(interface{ DB() *sql.DB })
	if !ok {
		t.Fatal("pg store must expose DB() for seam stores")
	}
	return db.DB()
}

func TestPGSeemStores75(t *testing.T) {
	db := pgDB75(t)
	suffix := newTestUUID()[:8]
	eventID := "evt_pg75_" + suffix
	bookingID := "bk_pg75_" + suffix

	// --- seen store: dedupe survives a "restart" ----------------------
	seen1, err := partnerbridge.NewPostgresSeenStore(db)
	if err != nil {
		t.Fatal(err)
	}
	if seen1.SeenAndMark(eventID) {
		t.Fatal("first sight must be new")
	}
	if !seen1.SeenAndMark(eventID) {
		t.Fatal("second sight must dedupe")
	}
	seen2, _ := partnerbridge.NewPostgresSeenStore(db) // restart
	if !seen2.SeenAndMark(eventID) {
		t.Fatal("dedupe must survive restart")
	}

	// --- projection store: fold + reload ------------------------------
	proj1, err := partnerbridge.NewPostgresProjectionStore(db)
	if err != nil {
		t.Fatal(err)
	}
	proj1.PutFarmIn(&partnerbridge.FarmInProjection{
		BookingID: bookingID, Tenant: "lisboa_prime", QuoteID: "q_pg75",
		AmountMinor: 2450, Currency: "EUR", Status: partnerbridge.FarmInCreated,
	})
	proj2, _ := partnerbridge.NewPostgresProjectionStore(db) // restart
	got, ok := proj2.GetFarmIn(bookingID)
	if !ok || got.Status != partnerbridge.FarmInCreated || got.AmountMinor != 2450 {
		t.Fatalf("projection lost across restart: %+v ok=%v", got, ok)
	}
	// upsert advances the state machine
	proj2.PutFarmIn(&partnerbridge.FarmInProjection{
		BookingID: bookingID, Tenant: "lisboa_prime", QuoteID: "q_pg75",
		AmountMinor: 2450, Currency: "EUR", DriverID: "drv_1",
		VehiclePlate: "P", Status: partnerbridge.FarmInAssigned,
	})
	got, _ = proj1.GetFarmIn(bookingID)
	if got.Status != partnerbridge.FarmInAssigned || got.DriverID != "drv_1" {
		t.Fatalf("upsert did not advance: %+v", got)
	}
	if _, ok := proj1.GetFarmIn("bk_pg75_missing"); ok {
		t.Fatal("unknown booking must report not-found")
	}
}

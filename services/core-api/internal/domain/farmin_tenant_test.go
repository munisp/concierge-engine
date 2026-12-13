package domain

import "testing"

type byBookingStore struct {
	memFarmRecordStore
	rec *FarmInRecord
}

func (b *byBookingStore) FarmInRecordByBooking(id string) (*FarmInRecord, bool) {
	if b.rec != nil && b.rec.BookingID == id {
		return b.rec, true
	}
	return nil, false
}

func TestTenantForBooking(t *testing.T) {
	s := &FarmInService{records: map[string]*FarmInRecord{
		"t1/r1/i1": {TenantID: "biz-mem", BookingID: "bk_mem"},
	}}
	if id, ok := s.TenantForBooking("bk_mem"); !ok || id != "biz-mem" {
		t.Fatalf("memory record: got %q %v", id, ok)
	}
	if _, ok := s.TenantForBooking("bk_db"); ok {
		t.Fatal("no store: unknown booking must not resolve")
	}
	s.store = &byBookingStore{rec: &FarmInRecord{TenantID: "biz-db", BookingID: "bk_db"}}
	if id, ok := s.TenantForBooking("bk_db"); !ok || id != "biz-db" {
		t.Fatalf("durable record: got %q %v", id, ok)
	}
	if _, ok := s.TenantForBooking(""); ok {
		t.Fatal("empty booking id must not resolve")
	}
}

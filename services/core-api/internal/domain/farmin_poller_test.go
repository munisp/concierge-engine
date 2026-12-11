package domain

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/partnerbridge"
)

func TestPollerDisabledWhenUnconfigured(t *testing.T) {
	store := partnerbridge.NewMapProjectionStore()
	proj, _ := partnerbridge.NewProjector(store)
	p, err := NewFarmInPoller("", "key", proj, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.IsDisabled() {
		t.Fatal("expected disabled when URL empty")
	}
}

func TestPollAppliesTransitionIdempotently(t *testing.T) {
	statusCalls := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		statusCalls++
		json.NewEncoder(w).Encode(map[string]string{"status": "assigned"})
	}))
	defer ts.Close()

	store := partnerbridge.NewMapProjectionStore()
	// Seed the projection with booking.created so the poller's assignment is valid.
	store.PutFarmIn(&partnerbridge.FarmInProjection{
		BookingID: "bk_1", Tenant: "t1", QuoteID: "q_1",
		AmountMinor: 100, Currency: "EUR", Status: partnerbridge.FarmInCreated,
	})
	proj, _ := partnerbridge.NewProjector(store)
	rec := &FarmInRecord{ID: "fi_1", TenantID: "t1", RequestID: "sr_1", ItemID: "it_1", BookingID: "bk_1", AmountMinor: 100, Currency: "EUR"}
	memStore := &memFarmRecordStore{records: map[string]*FarmInRecord{"t1/sr_1/it_1": rec}}

	clock := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	p, err := NewFarmInPoller(ts.URL, "key", proj, memStore, nil, func() time.Time { return clock })
	if err != nil {
		t.Fatal(err)
	}
	if p.IsDisabled() {
		t.Fatal("expected enabled")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	p.poll(ctx)

	projRecord, ok := store.GetFarmIn("bk_1")
	if !ok {
		t.Fatal("expected projection after poll")
	}
	if projRecord.Status != partnerbridge.FarmInAssigned {
		t.Fatalf("expected assigned, got %s", projRecord.Status)
	}

	// Second poll: idempotent — same state, no error
	p.poll(ctx)
	projRecord2, _ := store.GetFarmIn("bk_1")
	if projRecord2.Status != partnerbridge.FarmInAssigned {
		t.Fatalf("idempotent replay changed state: %s", projRecord2.Status)
	}
}

func TestPollErrorSurfaced(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	store := partnerbridge.NewMapProjectionStore()
	store.PutFarmIn(&partnerbridge.FarmInProjection{
		BookingID: "bk_2", Tenant: "t1", QuoteID: "q_2",
		AmountMinor: 100, Currency: "EUR", Status: partnerbridge.FarmInCreated,
	})
	proj, _ := partnerbridge.NewProjector(store)
	rec := &FarmInRecord{ID: "fi_2", TenantID: "t1", RequestID: "sr_2", ItemID: "it_2", BookingID: "bk_2", AmountMinor: 100, Currency: "EUR"}
	memStore := &memFarmRecordStore{records: map[string]*FarmInRecord{"t1/sr_2/it_2": rec}}

	p, _ := NewFarmInPoller(ts.URL, "key", proj, memStore, nil, time.Now)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	p.poll(ctx)
	if p.LastError() == "" {
		t.Fatal("expected error surfaced after failed poll")
	}
}

type memFarmRecordStore struct {
	records map[string]*FarmInRecord
}

func (m *memFarmRecordStore) GetFarmInRecord(tenantID, requestID, itemID string) (*FarmInRecord, bool) {
	r, ok := m.records[tenantID+"/"+requestID+"/"+itemID]
	return r, ok
}
func (m *memFarmRecordStore) PutFarmInRecord(rec *FarmInRecord) error {
	m.records[rec.TenantID+"/"+rec.RequestID+"/"+rec.ItemID] = rec
	return nil
}
func (m *memFarmRecordStore) FarmInRecords(tenantID, requestID string) []*FarmInRecord {
	var out []*FarmInRecord
	for k, r := range m.records {
		if r.TenantID == tenantID && r.RequestID == requestID {
			out = append(out, r)
		}
		_ = k
	}
	return out
}
func (m *memFarmRecordStore) AllFarmInRecords() []*FarmInRecord {
	var out []*FarmInRecord
	for _, r := range m.records {
		out = append(out, r)
	}
	return out
}

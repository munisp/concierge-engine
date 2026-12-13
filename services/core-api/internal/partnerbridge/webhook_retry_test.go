package partnerbridge

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// A refused event must stay retryable: LiveryOS redelivers it, and the
// redelivery is processed — not acked as a duplicate and silently lost.
func TestRefusedEventIsProcessedOnRetry(t *testing.T) {
	const secret = "s3cret"
	h, store := buildHandler(t, secret)
	now := time.Now().UTC().Format(time.RFC3339)
	ev := func(id, typ, payload string) string {
		return fmt.Sprintf(`{"event_id":%q,"type":%q,"tenant":"lagos_vip","occurred_at":%q,"payload":%s}`,
			id, typ, now, payload)
	}
	assign := ev("evt_assign", "trip.assigned",
		`{"booking_id":"bk_r","driver_id":"D1","vehicle_plate":"P1"}`)
	// booking not known yet -> refused (422)
	if code := post(t, h, assign, sign(secret, assign)); code != http.StatusUnprocessableEntity {
		t.Fatalf("assignment before booking: got %d, want 422", code)
	}
	created := ev("evt_created", "booking.created",
		`{"booking_id":"bk_r","quote_id":"q","amount_minor":4500000,"currency":"NGN"}`)
	if code := post(t, h, created, sign(secret, created)); code != http.StatusOK {
		t.Fatalf("booking.created: got %d", code)
	}
	if code := post(t, h, assign, sign(secret, assign)); code != http.StatusOK {
		t.Fatalf("retried assignment: got %d, want 200", code)
	}
	if p, ok := store.GetFarmIn("bk_r"); !ok || p.Status != FarmInAssigned {
		t.Fatalf("retry was acked but not applied: %+v", p)
	}
	// and a zone-less timestamp is refused every time (never a duplicate ack)
	naive := `{"event_id":"evt_naive","type":"trip.status_changed","tenant":"lagos_vip","occurred_at":"2026-12-13T15:49:20","payload":{"booking_id":"bk_r","status":"EN_ROUTE"}}`
	for i := 0; i < 2; i++ {
		if code := post(t, h, naive, sign(secret, naive)); code != http.StatusBadRequest {
			t.Fatalf("naive timestamp try %d: got %d, want 400", i, code)
		}
	}
}

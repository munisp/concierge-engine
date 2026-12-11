package partnerbridge

// Webhook handler end-to-end: the REAL LiveryOS lifecycle envelopes
// (flow fixtures, signed by LiveryOS's outbox) are POSTed over HTTP into
// the handler; the projection must fold them to settled. Status-code
// contract: 200 processed/duplicate, 400 forged, 422 incoherent.

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func buildHandler(t *testing.T, secret string) (http.Handler, ProjectionStore) {
	t.Helper()
	r, err := NewReceiver(secret, NewMapSeenStore())
	if err != nil {
		t.Fatal(err)
	}
	store := NewMapProjectionStore()
	p, err := NewProjector(store)
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewWebhookHandler(r, p)
	if err != nil {
		t.Fatal(err)
	}
	return h, store
}

func post(t *testing.T, h http.Handler, body, sig string) int {
	t.Helper()
	req := httptest.NewRequest("POST", "/webhooks/liveryos",
		bytes.NewBufferString(body))
	req.Header.Set("X-LiveryOS-Signature", sig)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func sign(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestWebhookHandlerFoldsRealLiveryOSSequence(t *testing.T) {
	f := readFlowFixture(t, "flow_pt_sequence.json")
	h, store := buildHandler(t, f.Secret)
	for _, fe := range f.Events {
		if code := post(t, h, fe.Body, fe.Signature); code != http.StatusOK {
			t.Fatalf("%s: got %d, want 200", fe.Type, code)
		}
		// redelivery acks without reprocessing
		if code := post(t, h, fe.Body, fe.Signature); code != http.StatusOK {
			t.Fatalf("%s redelivery: got %d, want 200 (ack)", fe.Type, code)
		}
	}
	got, ok := store.GetFarmIn(f.BookingResponse.BookingID)
	if !ok {
		t.Fatal("projection missing after full sequence")
	}
	if got.Status != FarmInSettled {
		t.Fatalf("want settled, got %+v", got)
	}
	if got.AmountMinor != f.QuoteResponse.AmountMinor ||
		got.Currency != f.QuoteResponse.Currency {
		t.Fatalf("money thread broken: %+v", got)
	}
}

func TestWebhookHandlerRejectsForgery(t *testing.T) {
	f := readFlowFixture(t, "flow_pt_sequence.json")
	h, _ := buildHandler(t, f.Secret)
	body := f.Events[0].Body
	if code := post(t, h, body, sign("wrong-secret", body)); code != http.StatusBadRequest {
		t.Fatalf("forged signature: got %d, want 400", code)
	}
	if code := post(t, h, body, ""); code != http.StatusBadRequest {
		t.Fatalf("missing signature: got %d, want 400", code)
	}
}

func TestWebhookHandlerProjectionConflictIs422(t *testing.T) {
	f := readFlowFixture(t, "flow_pt_sequence.json")
	h, _ := buildHandler(t, f.Secret)
	// deliver the fixture's first event so the booking exists...
	if code := post(t, h, f.Events[0].Body, f.Events[0].Signature); code != http.StatusOK {
		t.Fatal(code)
	}
	// ...then a DIFFERENT (self-signed, authentic-looking) booking.created
	// with a drifted amount for the same booking_id: authentic but
	// incoherent -> 422, dead-letter territory for the outbox.
	var envelope map[string]any
	if err := json.Unmarshal([]byte(f.Events[0].Body), &envelope); err != nil {
		t.Fatal(err)
	}
	envelope["event_id"] = "evt_drifted_1"
	envelope["payload"].(map[string]any)["amount_minor"] = 9999
	drifted, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	code := post(t, h, string(drifted), sign(f.Secret, string(drifted)))
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("incoherent event: got %d, want 422", code)
	}
}

func TestWebhookHandlerHalfWiredRefused(t *testing.T) {
	if _, err := NewWebhookHandler(nil, nil); err == nil {
		t.Fatal("nil receiver/projector must refuse — half-wired is fail-closed")
	}
}

// --- Phase AK/AL: freshness window, stats endpoint -------------------------

func TestWebhookHandlerRejectsFutureDatedEvent(t *testing.T) {
	f := readFlowFixture(t, "flow_pt_sequence.json")
	h, _ := buildHandler(t, f.Secret)
	var envelope map[string]any
	if err := json.Unmarshal([]byte(f.Events[0].Body), &envelope); err != nil {
		t.Fatal(err)
	}
	envelope["event_id"] = "evt_future_1"
	envelope["occurred_at"] = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	body, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if code := post(t, h, string(body), sign(f.Secret, string(body))); code != http.StatusBadRequest {
		t.Fatalf("future-dated event: got %d, want 400", code)
	}
}

func TestWebhookHandlerRejectsMalformedTimestamp(t *testing.T) {
	f := readFlowFixture(t, "flow_pt_sequence.json")
	h, _ := buildHandler(t, f.Secret)
	var envelope map[string]any
	if err := json.Unmarshal([]byte(f.Events[0].Body), &envelope); err != nil {
		t.Fatal(err)
	}
	envelope["event_id"] = "evt_badts_1"
	envelope["occurred_at"] = "not-a-timestamp"
	body, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if code := post(t, h, string(body), sign(f.Secret, string(body))); code != http.StatusBadRequest {
		t.Fatalf("malformed occurred_at: got %d, want 400", code)
	}
}

func TestWebhookStatsEndpointCountsOutcomes(t *testing.T) {
	f := readFlowFixture(t, "flow_pt_sequence.json")
	h, _ := buildHandler(t, f.Secret)
	// one processed + its duplicate + one forged
	if code := post(t, h, f.Events[0].Body, f.Events[0].Signature); code != http.StatusOK {
		t.Fatal(code)
	}
	post(t, h, f.Events[0].Body, f.Events[0].Signature)
	post(t, h, f.Events[0].Body, sign("wrong", f.Events[0].Body))

	req := httptest.NewRequest("GET", "/webhooks/liveryos/stats", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("stats: got %d", rec.Code)
	}
	var stats map[string]int64
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	if stats["processed"] != 1 || stats["duplicate_ack"] != 1 || stats["rejected"] != 1 {
		t.Fatalf("stats miscounted: %+v", stats)
	}
}

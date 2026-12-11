package partnerbridge

// Demand-side end-to-end lifecycle verification.
//
// The full arc: CE accepts a booking demand-side, farms it into LiveryOS
// (outbound partner edge request), receives signed webhook events back,
// and folds them idempotently through the projector.  Every path is
// hermetic — fake transports, in-memory stores, fixed secrets/clock.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// --- deterministic test fixtures ---

const (
	fixtureSecret   = "test-webhook-secret-00000000000000000001"
	fixtureTenantPT = "lisboa_prime"
	fixtureTenantNG = "lagos_prime"
	fixtureQuoteID  = "q_test_001"
	fixtureBookingID = "bk_test_001"
	fixtureDriverID = "drv_test_001"
	fixtureInvoiceID = "inv_test_001"
	fixtureCorrID   = "sr_test_001"
)

var fixtureClock = func() time.Time {
	return time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
}

// --- helpers ---

func makeSig(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func makeEventBody(t *testing.T, id, typ, tenant string, payload map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"event_id":    id,
		"type":        typ,
		"tenant":      tenant,
		"occurred_at": fixtureClock().Format(time.RFC3339),
		"payload":     payload,
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fakeRoundTrip records requests and returns canned responses.
type fakeRoundTrip struct {
	responses []*http.Response
	err       error
	reqs      []*http.Request
	idx       int
}

func (f *fakeRoundTrip) Do(req *http.Request) (*http.Response, error) {
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return nil, f.err
	}
	if f.idx >= len(f.responses) {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(bytes.NewReader([]byte("{}"))),
			Header:     make(http.Header),
		}, nil
	}
	r := f.responses[f.idx]
	f.idx++
	return r, nil
}

func newLifecycleClient(t *testing.T, rt *fakeRoundTrip) *Client {
	t.Helper()
	c, err := NewClient("https://livery.test", "pk-test", "PT", rt)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return c
}

func newHandler(t *testing.T, secret string, now func() time.Time) (http.Handler, ProjectionStore) {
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
	h, err := NewWebhookHandler(r, p, WithWebhookClock(now))
	if err != nil {
		t.Fatal(err)
	}
	return h, store
}

func postWebhook(t *testing.T, h http.Handler, body, sig string) int {
	t.Helper()
	req := httptest.NewRequest("POST", "/webhooks/liveryos",
		bytes.NewBufferString(body))
	req.Header.Set("X-LiveryOS-Signature", sig)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

// --- 1a) Full demand-side lifecycle -----------------------------------------

func TestLifecycleFarmInAndWebhookFold(t *testing.T) {
	// 1. CE farms demand into LiveryOS (outbound partner edge).
	quoteResp := `{"quote_id":"` + fixtureQuoteID + `","amount_minor":2450,"currency":"EUR","expires_at":"2026-12-12T00:00:00Z","engine":"rate-engine"}`
	bookingResp := `{"booking_id":"` + fixtureBookingID + `","status":"confirmed","tenant":"` + fixtureTenantPT + `"}`

	rt := &fakeRoundTrip{
		responses: []*http.Response{
			{StatusCode: 200, Body: io.NopCloser(bytes.NewReader([]byte(quoteResp))), Header: make(http.Header)},
			{StatusCode: 200, Body: io.NopCloser(bytes.NewReader([]byte(bookingResp))), Header: make(http.Header)},
		},
	}
	c := newLifecycleClient(t, rt)

	q, err := c.RequestQuote(context.Background(), &QuoteRequest{
		Pickup: "R. Augusta 120, Lisboa", Dropoff: "Aeroporto Humberto Delgado",
		PickupAt: "2026-12-12T09:30:00Z", Passengers: 2,
		ServiceType: "transport", Currency: "EUR", CorrelationID: fixtureCorrID,
	})
	if err != nil {
		t.Fatalf("RequestQuote: %v", err)
	}
	if q.QuoteID != fixtureQuoteID || q.AmountMinor != 2450 || q.Currency != "EUR" {
		t.Fatalf("bad quote: %+v", q)
	}

	b, err := c.CreateBooking(context.Background(), &BookingRequest{
		QuoteID: fixtureQuoteID, CorrelationID: fixtureCorrID,
		IdempotencyKey: "idem-" + fixtureCorrID,
	})
	if err != nil {
		t.Fatalf("CreateBooking: %v", err)
	}
	if b.BookingID != fixtureBookingID {
		t.Fatalf("bad booking: %+v", b)
	}

	// 2. LiveryOS sends signed webhook events back.
	h, store := newHandler(t, fixtureSecret, fixtureClock)

	// booking.created
	body1 := makeEventBody(t, "evt_1", "booking.created", fixtureTenantPT, map[string]any{
		"booking_id": fixtureBookingID, "quote_id": fixtureQuoteID,
		"amount_minor": 2450, "currency": "EUR",
	})
	sig1 := makeSig(fixtureSecret, body1)
	if code := postWebhook(t, h, string(body1), sig1); code != http.StatusOK {
		t.Fatalf("booking.created: got %d, want 200", code)
	}

	// trip.assigned
	body2 := makeEventBody(t, "evt_2", "trip.assigned", fixtureTenantPT, map[string]any{
		"booking_id": fixtureBookingID, "driver_id": fixtureDriverID,
		"vehicle_plate": "12-AB-34",
	})
	sig2 := makeSig(fixtureSecret, body2)
	if code := postWebhook(t, h, string(body2), sig2); code != http.StatusOK {
		t.Fatalf("trip.assigned: got %d, want 200", code)
	}

	// invoice.paid
	body3 := makeEventBody(t, "evt_3", "invoice.paid", fixtureTenantPT, map[string]any{
		"booking_id": fixtureBookingID, "invoice_id": fixtureInvoiceID,
		"amount_minor": 2450, "currency": "EUR",
	})
	sig3 := makeSig(fixtureSecret, body3)
	if code := postWebhook(t, h, string(body3), sig3); code != http.StatusOK {
		t.Fatalf("invoice.paid: got %d, want 200", code)
	}

	// 3. Verify folded state.
	got, ok := store.GetFarmIn(fixtureBookingID)
	if !ok {
		t.Fatal("projection missing after full sequence")
	}
	if got.Status != FarmInSettled {
		t.Fatalf("want settled, got %+v", got)
	}
	if got.AmountMinor != 2450 || got.Currency != "EUR" || got.DriverID != fixtureDriverID || got.InvoiceID != fixtureInvoiceID {
		t.Fatalf("money thread or driver broken: %+v", got)
	}

	// 4. Idempotent replay of webhooks (same event bodies, same signatures).
	if code := postWebhook(t, h, string(body1), sig1); code != http.StatusOK {
		t.Fatalf("replay booking.created: got %d, want 200 (duplicate ack)", code)
	}
	if code := postWebhook(t, h, string(body2), sig2); code != http.StatusOK {
		t.Fatalf("replay trip.assigned: got %d, want 200", code)
	}
	if code := postWebhook(t, h, string(body3), sig3); code != http.StatusOK {
		t.Fatalf("replay invoice.paid: got %d, want 200", code)
	}
	got2, _ := store.GetFarmIn(fixtureBookingID)
	if got2.Status != FarmInSettled || got2.DriverID != fixtureDriverID {
		t.Fatalf("replay mutated state: %+v", got2)
	}
}

func TestLifecycleHMACVerifiesAndTamperedFails(t *testing.T) {
	h, _ := newHandler(t, fixtureSecret, fixtureClock)
	body := makeEventBody(t, "evt_1", "booking.created", fixtureTenantPT, map[string]any{
		"booking_id": "bk_hmac_1", "quote_id": "q_1",
		"amount_minor": 1000, "currency": "EUR",
	})
	goodSig := makeSig(fixtureSecret, body)

	// Good signature → accepted.
	if code := postWebhook(t, h, string(body), goodSig); code != http.StatusOK {
		t.Fatalf("good sig: got %d, want 200", code)
	}

	// Tampered body (different booking_id) with original sig → rejected.
	tampered := makeEventBody(t, "evt_1", "booking.created", fixtureTenantPT, map[string]any{
		"booking_id": "bk_tampered", "quote_id": "q_1",
		"amount_minor": 1000, "currency": "EUR",
	})
	if code := postWebhook(t, h, string(tampered), goodSig); code != http.StatusBadRequest {
		t.Fatalf("tampered body with original sig: got %d, want 400", code)
	}

	// Wrong secret → rejected.
	badSig := makeSig("wrong-secret", body)
	if code := postWebhook(t, h, string(body), badSig); code != http.StatusBadRequest {
		t.Fatalf("wrong secret: got %d, want 400", code)
	}

	// Missing signature → rejected.
	if code := postWebhook(t, h, string(body), ""); code != http.StatusBadRequest {
		t.Fatalf("missing sig: got %d, want 400", code)
	}
}

func TestLifecycleStatementReadyEURAndNGNBucketsNeverMixed(t *testing.T) {
	h, store := newHandler(t, fixtureSecret, fixtureClock)

	// EUR tenant statement.
	bodyEUR := makeEventBody(t, "evt_stmt_eur", "affiliate.statement_ready", fixtureTenantPT, map[string]any{
		"partner_ref":    "aff-pt-01",
		"statement_id":   "stmt_eur_001",
		"line_count":     5,
		"unpriced_lines": []string{"B-1"},
		"nets":           map[string]any{"EUR": -5000},
		"markdown":       "# PT Settlement",
	})
	if code := postWebhook(t, h, string(bodyEUR), makeSig(fixtureSecret, bodyEUR)); code != http.StatusOK {
		t.Fatalf("EUR statement: got %d, want 200", code)
	}

	spEUR, ok := store.GetStatement("stmt_eur_001")
	if !ok {
		t.Fatal("EUR statement not projected")
	}
	if spEUR.Tenant != fixtureTenantPT {
		t.Fatalf("tenant mismatch: got %q", spEUR.Tenant)
	}
	if len(spEUR.Nets) != 1 || spEUR.Nets["EUR"] != -5000 {
		t.Fatalf("EUR nets wrong: %+v", spEUR.Nets)
	}

	// NGN tenant statement — separate bucket, never mixed with EUR.
	bodyNGN := makeEventBody(t, "evt_stmt_ngn", "affiliate.statement_ready", fixtureTenantNG, map[string]any{
		"partner_ref":    "aff-ng-01",
		"statement_id":   "stmt_ngn_001",
		"line_count":     3,
		"unpriced_lines": []string{},
		"nets":           map[string]any{"NGN": 15000},
		"markdown":       "# NG Settlement",
	})
	if code := postWebhook(t, h, string(bodyNGN), makeSig(fixtureSecret, bodyNGN)); code != http.StatusOK {
		t.Fatalf("NGN statement: got %d, want 200", code)
	}

	spNGN, ok := store.GetStatement("stmt_ngn_001")
	if !ok {
		t.Fatal("NGN statement not projected")
	}
	if spNGN.Tenant != fixtureTenantNG {
		t.Fatalf("tenant mismatch: got %q", spNGN.Tenant)
	}
	if len(spNGN.Nets) != 1 || spNGN.Nets["NGN"] != 15000 {
		t.Fatalf("NGN nets wrong: %+v", spNGN.Nets)
	}

	// Verify EUR statement was NOT affected by NGN statement.
	spEUR2, _ := store.GetStatement("stmt_eur_001")
	if _, hasNGN := spEUR2.Nets["NGN"]; hasNGN {
		t.Fatal("EUR bucket contaminated with NGN — currencies must NEVER be blended")
	}
	if spEUR2.Nets["EUR"] != -5000 {
		t.Fatalf("EUR statement mutated by NGN event: %+v", spEUR2.Nets)
	}
}

func TestLifecycleStatementReplayIdempotent(t *testing.T) {
	h, store := newHandler(t, fixtureSecret, fixtureClock)

	body := makeEventBody(t, "evt_stmt_1", "affiliate.statement_ready", fixtureTenantPT, map[string]any{
		"partner_ref":    "aff-01",
		"statement_id":   "stmt_replay_001",
		"line_count":     2,
		"unpriced_lines": []string{},
		"nets":           map[string]any{"EUR": -1200},
		"markdown":       "# Replay Test",
	})
	sig := makeSig(fixtureSecret, body)

	// First delivery.
	if code := postWebhook(t, h, string(body), sig); code != http.StatusOK {
		t.Fatalf("first delivery: got %d, want 200", code)
	}
	sp1, _ := store.GetStatement("stmt_replay_001")

	// Replay with same content = idempotent no-op.
	if code := postWebhook(t, h, string(body), sig); code != http.StatusOK {
		t.Fatalf("replay: got %d, want 200 (duplicate ack)", code)
	}
	sp2, _ := store.GetStatement("stmt_replay_001")
	if sp1.LineCount != sp2.LineCount || sp1.Nets["EUR"] != sp2.Nets["EUR"] {
		t.Fatalf("replay mutated statement: before %+v, after %+v", sp1, sp2)
	}
}

func TestLifecycleStatementDriftedTotalsConflict(t *testing.T) {
	h, _ := newHandler(t, fixtureSecret, fixtureClock)

	body := makeEventBody(t, "evt_stmt_1", "affiliate.statement_ready", fixtureTenantPT, map[string]any{
		"partner_ref":    "aff-01",
		"statement_id":   "stmt_drift_001",
		"line_count":     2,
		"unpriced_lines": []string{},
		"nets":           map[string]any{"EUR": -1200},
		"markdown":       "# Drift Test",
	})
	if code := postWebhook(t, h, string(body), makeSig(fixtureSecret, body)); code != http.StatusOK {
		t.Fatalf("first: got %d, want 200", code)
	}

	// Same statement_id with different nets = conflict.
	bodyDrift := makeEventBody(t, "evt_stmt_2", "affiliate.statement_ready", fixtureTenantPT, map[string]any{
		"partner_ref":    "aff-01",
		"statement_id":   "stmt_drift_001",
		"line_count":     2,
		"unpriced_lines": []string{},
		"nets":           map[string]any{"EUR": -9999},
		"markdown":       "# Drift Test",
	})
	if code := postWebhook(t, h, string(bodyDrift), makeSig(fixtureSecret, bodyDrift)); code != http.StatusUnprocessableEntity {
		t.Fatalf("drifted statement: got %d, want 422", code)
	}
}

func TestLifecycleUnknownAndMissingFieldsRefused(t *testing.T) {
	h, _ := newHandler(t, fixtureSecret, fixtureClock)

	// Unknown topic is rejected by receiver before projector.
	bodyUnknown := makeEventBody(t, "evt_bad", "admin.purge_all", fixtureTenantPT, map[string]any{})
	if code := postWebhook(t, h, string(bodyUnknown), makeSig(fixtureSecret, bodyUnknown)); code != http.StatusBadRequest {
		t.Fatalf("unknown topic: got %d, want 400", code)
	}

	// booking.created missing required fields → projection conflict (422).
	bodyMissing := makeEventBody(t, "evt_miss", "booking.created", fixtureTenantPT, map[string]any{
		"booking_id": "bk_miss", "quote_id": "q_miss",
		// amount_minor and currency missing
	})
	if code := postWebhook(t, h, string(bodyMissing), makeSig(fixtureSecret, bodyMissing)); code != http.StatusUnprocessableEntity {
		t.Fatalf("missing fields: got %d, want 422", code)
	}

	// statement_ready missing statement_id → projection conflict (422).
	bodyStmtMissing := makeEventBody(t, "evt_stmt_miss", "affiliate.statement_ready", fixtureTenantPT, map[string]any{
		"partner_ref": "aff-01",
		// statement_id missing
	})
	if code := postWebhook(t, h, string(bodyStmtMissing), makeSig(fixtureSecret, bodyStmtMissing)); code != http.StatusUnprocessableEntity {
		t.Fatalf("missing statement_id: got %d, want 422", code)
	}
}

// --- 1b) Honesty paths -------------------------------------------------------

func TestLifecycleUnsignedWebhookRejectedBeforeProcessing(t *testing.T) {
	h, _ := newHandler(t, fixtureSecret, fixtureClock)
	body := makeEventBody(t, "evt_1", "booking.created", fixtureTenantPT, map[string]any{
		"booking_id": "bk_1", "quote_id": "q_1",
		"amount_minor": 1000, "currency": "EUR",
	})

	// No signature header at all.
	if code := postWebhook(t, h, string(body), ""); code != http.StatusBadRequest {
		t.Fatalf("unsigned: got %d, want 400", code)
	}

	// Mis-signed (wrong prefix).
	if code := postWebhook(t, h, string(body), "md5=deadbeef"); code != http.StatusBadRequest {
		t.Fatalf("bad prefix: got %d, want 400", code)
	}

	// Mis-signed (hex garbage).
	if code := postWebhook(t, h, string(body), "sha256=nothex"); code != http.StatusBadRequest {
		t.Fatalf("bad hex: got %d, want 400", code)
	}
}

func TestLifecycleMissingStoreConfigFailsClosed(t *testing.T) {
	// Nil projection store must refuse construction.
	_, err := NewProjector(nil)
	if err == nil {
		t.Fatal("nil store must fail closed")
	}
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nil store error must wrap ErrNotConfigured, got %v", err)
	}

	// Nil seen store must refuse construction.
	_, err = NewReceiver(fixtureSecret, nil)
	if err == nil {
		t.Fatal("nil seen store must fail closed")
	}
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nil seen store error must wrap ErrNotConfigured, got %v", err)
	}

	// Empty secret must refuse construction.
	_, err = NewReceiver("", NewMapSeenStore())
	if err == nil {
		t.Fatal("empty secret must fail closed")
	}
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("empty secret error must wrap ErrNotConfigured, got %v", err)
	}

	// Half-wired webhook handler must refuse construction.
	store := NewMapProjectionStore()
	p, _ := NewProjector(store)
	_, err = NewWebhookHandler(nil, p)
	if err == nil {
		t.Fatal("nil receiver in handler must fail closed")
	}
	_, err = NewWebhookHandler(NewReceiverMust(t, fixtureSecret), nil)
	if err == nil {
		t.Fatal("nil projector in handler must fail closed")
	}
}

// NewReceiverMust is a test helper that panics on error.
func NewReceiverMust(t *testing.T, secret string) *Receiver {
	t.Helper()
	r, err := NewReceiver(secret, NewMapSeenStore())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// --- 1c) Determinism / hermetic tests ----------------------------------------

func TestLifecycleFixedClockAndKeys(t *testing.T) {
	// Two independent runs with identical inputs must produce identical
	// outputs — no time.Now leakage, no randomness.
	var results []string
	for i := 0; i < 2; i++ {
		h, store := newHandler(t, fixtureSecret, fixtureClock)
		body := makeEventBody(t, "evt_1", "booking.created", fixtureTenantPT, map[string]any{
			"booking_id": "bk_det_1", "quote_id": "q_det_1",
			"amount_minor": 3333, "currency": "EUR",
		})
		postWebhook(t, h, string(body), makeSig(fixtureSecret, body))
		p, _ := store.GetFarmIn("bk_det_1")
		results = append(results, string(p.Status))
	}
	if results[0] != results[1] {
		t.Fatalf("non-deterministic: run 0 = %q, run 1 = %q", results[0], results[1])
	}
}

func TestLifecycleWebhookSequenceDeterministic(t *testing.T) {
	// Run the full 3-event webhook sequence twice independently.
	for run := 0; run < 2; run++ {
		h, store := newHandler(t, fixtureSecret, fixtureClock)
		bodies := [][]byte{
			makeEventBody(t, "evt_1", "booking.created", fixtureTenantPT, map[string]any{
				"booking_id": "bk_seq_1", "quote_id": "q_seq_1",
				"amount_minor": 5000, "currency": "EUR",
			}),
			makeEventBody(t, "evt_2", "trip.assigned", fixtureTenantPT, map[string]any{
				"booking_id": "bk_seq_1", "driver_id": "drv_seq_1",
				"vehicle_plate": "ZZ-99-00",
			}),
			makeEventBody(t, "evt_3", "invoice.paid", fixtureTenantPT, map[string]any{
				"booking_id": "bk_seq_1", "invoice_id": "inv_seq_1",
				"amount_minor": 5000, "currency": "EUR",
			}),
		}
		for _, b := range bodies {
			if code := postWebhook(t, h, string(b), makeSig(fixtureSecret, b)); code != http.StatusOK {
				t.Fatalf("run %d: got %d, want 200", run, code)
			}
		}
		p, ok := store.GetFarmIn("bk_seq_1")
		if !ok || p.Status != FarmInSettled || p.AmountMinor != 5000 || p.Currency != "EUR" {
			t.Fatalf("run %d: bad fold %+v", run, p)
		}
	}
}

// --- Composition-gap regression: trip.status_changed -------------------------
//
// The supply side emits trip.status_changed (driver en-route, arrived,
// passenger-on-board, completed).  CE does not yet need to act on every
// micro-transition, but the receiver must accept the event (it is in
// AllowedTopics) and the projector must handle it gracefully — either
// by folding useful fields or by acknowledging it as a known no-op.
//
// Keeping public APIs stable: we add minimal handling so the event does
// not fall through to ErrUnknownTopic.

func TestLifecycleTripStatusChangedKnownNoOp(t *testing.T) {
	// First create a booking so the status change has something to attach to.
	p, store := newProj(t)
	_ = p.Apply(ev(t, "e1", "booking.created", fixtureTenantPT, map[string]any{
		"booking_id": "bk_status_1", "quote_id": "q_1",
		"amount_minor": 1000, "currency": "EUR",
	}))

	// trip.status_changed is a known topic; the projector should not error.
	err := p.Apply(ev(t, "e2", "trip.status_changed", fixtureTenantPT, map[string]any{
		"booking_id": "bk_status_1", "status": "driver_arrived",
	}))
	if err != nil {
		t.Fatalf("trip.status_changed must not error: %v", err)
	}

	// The farm-in projection itself is unchanged — we do not track micro-
	// transitions in the FarmInProjection (they are in the event stream).
	got, _ := store.GetFarmIn("bk_status_1")
	if got.Status != FarmInCreated {
		t.Fatalf("status changed mutated projection: %+v", got)
	}
}

func TestLifecycleWebhookAcceptsTripStatusChanged(t *testing.T) {
	// The webhook handler must accept trip.status_changed as a known topic
	// (it is in AllowedTopics) even though the projector treats it as a
	// no-op for now.
	h, _ := newHandler(t, fixtureSecret, fixtureClock)

	// Seed a booking first through the handler so the event has context.
	bodyCreate := makeEventBody(t, "evt_1", "booking.created", fixtureTenantPT, map[string]any{
		"booking_id": "bk_status_2", "quote_id": "q_1",
		"amount_minor": 1000, "currency": "EUR",
	})
	if code := postWebhook(t, h, string(bodyCreate), makeSig(fixtureSecret, bodyCreate)); code != http.StatusOK {
		t.Fatalf("create: got %d, want 200", code)
	}

	bodyStatus := makeEventBody(t, "evt_2", "trip.status_changed", fixtureTenantPT, map[string]any{
		"booking_id": "bk_status_2", "status": "completed",
	})
	if code := postWebhook(t, h, string(bodyStatus), makeSig(fixtureSecret, bodyStatus)); code != http.StatusOK {
		t.Fatalf("status changed: got %d, want 200", code)
	}
}

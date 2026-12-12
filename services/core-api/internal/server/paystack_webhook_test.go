// End-to-end Paystack webhook test: signed events settle intents, replay-safe,
// and out-of-order delivery is handled honestly.
package server_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/server"
	"concierge-engine/services/core-api/internal/store"
)

const paystackTestSecret = "sk_test_paystack_123456"

func paystackHeader(secret string, payload []byte) string {
	mac := hmac.New(sha512.New, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

// newPaystackFake stands up a fake Paystack API for tests: it answers
// POST /transaction/initialize with a hosted URL and echoes the intent
// reference back, so no real network call (or real key) is needed.
func newPaystackFake(t *testing.T) *httptest.Server {
	t.Helper()
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/transaction/initialize" {
			var in struct {
				Reference string `json:"reference"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"status":true,"message":"Authorization URL created","data":{"authorization_url":"https://pay.test/checkout/%s","reference":%q}}`, in.Reference, in.Reference)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(fake.Close)
	return fake
}

func TestPaystackWebhookEndToEnd(t *testing.T) {
	paystackFake := newPaystackFake(t)
	svc := domain.NewServices(store.NewMemory(), domain.Deps{PaystackKey: paystackTestSecret, PaystackBase: paystackFake.URL})
	srv := httptest.NewServer(server.New(svc))
	defer srv.Close()
	env := &testEnv{t: t, server: srv}

	var tenant model.Tenant
	env.do("POST", "/v1/platform/tenants", "", model.Tenant{
		Slug: "taylor-paystack", Name: "Taylor NG", Archetype: "flagship",
		PricingRules:    model.PricingRules{Currency: "NGN", PlatformFeePct: 0.03},
		Tier2LimitMinor: 10000000, // NGN-scale: above any test quote, keeps instant quoting
	}, http.StatusCreated, &tenant)
	env.tenantID = tenant.ID

	env.do("POST", "/v1/catalog", env.tenantID, model.CatalogService{
		Vertical: "CHAUFFEUR_POINT_TO_POINT", Name: "Sedan|business",
		BaseMinor: 50000, Currency: "NGN", PerKMMinor: 1000, AutoQuotable: true,
	}, http.StatusCreated, nil)

	var res domain.ResolveResult
	env.do("POST", "/v1/clients/resolve", env.tenantID,
		map[string]string{"phone": "+2348012345678", "name": "Chukwuemeka"}, http.StatusOK, &res)

	var sr model.ServiceRequest
	env.do("POST", "/v1/requests", env.tenantID, map[string]any{
		"client_id": res.Client.ID, "idempotency_key": "sr-ps",
		"items": []model.ServiceItem{{
			Vertical:  "CHAUFFEUR_POINT_TO_POINT",
			PickupLat: 6.52, PickupLng: 3.37, DropoffLat: 6.58, DropoffLng: 3.32,
			PickupAt: time.Now().Add(24 * time.Hour).Unix(), Passengers: 1,
		}},
	}, http.StatusCreated, &sr)

	var q model.Quote
	env.do("POST", "/v1/requests/"+sr.ID+"/quote", env.tenantID, nil, http.StatusOK, &q)

	var intent model.PaymentIntent
	env.do("POST", "/v1/payments/links", env.tenantID, map[string]string{
		"quote_id": q.ID, "mode": "FULL", "idempotency_key": "pay-ps-1",
	}, http.StatusCreated, &intent)

	postWebhook := func(payload []byte, sigHeader string, want int) {
		t.Helper()
		req, _ := http.NewRequest("POST", srv.URL+"/v1/payments/paystack/webhook", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		if sigHeader != "" {
			req.Header.Set("x-paystack-signature", sigHeader)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("webhook: got %d want %d", resp.StatusCode, want)
		}
	}

	event := []byte(fmt.Sprintf(`{
		"event": "charge.success",
		"data": {"reference": %q, "metadata": {
			"tenant_id": %q, "quote_id": %q, "intent_id": %q}}}`,
		intent.ID, env.tenantID, q.ID, intent.ID))

	// Unsigned and wrongly-signed events are rejected.
	postWebhook(event, "", http.StatusForbidden)
	postWebhook(event, paystackHeader("sk_test_wrong", event), http.StatusForbidden)

	// Correctly signed event settles: intent CAPTURED + split postings.
	postWebhook(event, paystackHeader(paystackTestSecret, event), http.StatusOK)

	var got model.PaymentIntent
	env.do("GET", "/v1/payments/intents/"+intent.ID, env.tenantID, nil, http.StatusOK, &got)
	if got.State != "CAPTURED" || got.PSPRef != intent.ID {
		t.Fatalf("intent not settled: %+v", got)
	}
	var postings []model.LedgerPosting
	env.do("GET", "/v1/payments/postings", env.tenantID, nil, http.StatusOK, &postings)
	if len(postings) != 2 {
		t.Fatalf("expected 2 split postings, got %d", len(postings))
	}

	// Tampered body with valid signature is rejected before side effects.
	forged := bytes.Replace(event, []byte(intent.ID), []byte("pi-forged"), 1)
	postWebhook(forged, paystackHeader(paystackTestSecret, event), http.StatusForbidden)
}

func TestPaystackWebhookReplayIdempotent(t *testing.T) {
	paystackFake := newPaystackFake(t)
	svc := domain.NewServices(store.NewMemory(), domain.Deps{PaystackKey: paystackTestSecret, PaystackBase: paystackFake.URL})
	srv := httptest.NewServer(server.New(svc))
	defer srv.Close()
	env := &testEnv{t: t, server: srv}

	var tenant model.Tenant
	env.do("POST", "/v1/platform/tenants", "", model.Tenant{
		Slug: "taylor-ps-replay", Name: "Taylor NG Replay", Archetype: "flagship",
		PricingRules:    model.PricingRules{Currency: "NGN", PlatformFeePct: 0.03},
		Tier2LimitMinor: 10000000, // NGN-scale: above any test quote, keeps instant quoting
	}, http.StatusCreated, &tenant)
	env.tenantID = tenant.ID

	env.do("POST", "/v1/catalog", env.tenantID, model.CatalogService{
		Vertical: "CHAUFFEUR_POINT_TO_POINT", Name: "Sedan|business",
		BaseMinor: 50000, Currency: "NGN", PerKMMinor: 1000, AutoQuotable: true,
	}, http.StatusCreated, nil)

	var res domain.ResolveResult
	env.do("POST", "/v1/clients/resolve", env.tenantID,
		map[string]string{"phone": "+2348012345678", "name": "Chukwuemeka"}, http.StatusOK, &res)

	var sr model.ServiceRequest
	env.do("POST", "/v1/requests", env.tenantID, map[string]any{
		"client_id": res.Client.ID, "idempotency_key": "sr-ps-replay",
		"items": []model.ServiceItem{{
			Vertical:  "CHAUFFEUR_POINT_TO_POINT",
			PickupLat: 6.52, PickupLng: 3.37, DropoffLat: 6.58, DropoffLng: 3.32,
			PickupAt: time.Now().Add(24 * time.Hour).Unix(), Passengers: 1,
		}},
	}, http.StatusCreated, &sr)

	var q model.Quote
	env.do("POST", "/v1/requests/"+sr.ID+"/quote", env.tenantID, nil, http.StatusOK, &q)

	var intent model.PaymentIntent
	env.do("POST", "/v1/payments/links", env.tenantID, map[string]string{
		"quote_id": q.ID, "mode": "FULL", "idempotency_key": "pay-ps-replay-1",
	}, http.StatusCreated, &intent)

	event := []byte(fmt.Sprintf(`{
		"event": "charge.success",
		"data": {"reference": %q, "metadata": {
			"tenant_id": %q, "quote_id": %q, "intent_id": %q}}}`,
		intent.ID, env.tenantID, q.ID, intent.ID))
	sig := paystackHeader(paystackTestSecret, event)

	// Replay the SAME signed webhook 3x — each must 200.
	for i := 0; i < 3; i++ {
		req, _ := http.NewRequest("POST", srv.URL+"/v1/payments/paystack/webhook", bytes.NewReader(event))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-paystack-signature", sig)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("replay %d: got %d want 200", i, resp.StatusCode)
		}
	}

	// Intent is CAPTURED.
	var got model.PaymentIntent
	env.do("GET", "/v1/payments/intents/"+intent.ID, env.tenantID, nil, http.StatusOK, &got)
	if got.State != "CAPTURED" {
		t.Fatalf("intent state: %s", got.State)
	}

	// Exactly 2 ledger postings — no duplicates from replays.
	var postings []model.LedgerPosting
	env.do("GET", "/v1/payments/postings", env.tenantID, nil, http.StatusOK, &postings)
	if len(postings) != 2 {
		t.Fatalf("expected 2 postings after 3 replays, got %d: %+v", len(postings), postings)
	}
}

func TestPaystackWebhookOutOfOrderRejection(t *testing.T) {
	paystackFake := newPaystackFake(t)
	svc := domain.NewServices(store.NewMemory(), domain.Deps{PaystackKey: paystackTestSecret, PaystackBase: paystackFake.URL})
	srv := httptest.NewServer(server.New(svc))
	defer srv.Close()
	env := &testEnv{t: t, server: srv}

	var tenant model.Tenant
	env.do("POST", "/v1/platform/tenants", "", model.Tenant{
		Slug: "taylor-ps-order", Name: "Taylor NG Order", Archetype: "flagship",
		PricingRules:    model.PricingRules{Currency: "NGN", PlatformFeePct: 0.03},
		Tier2LimitMinor: 10000000, // NGN-scale: above any test quote, keeps instant quoting
	}, http.StatusCreated, &tenant)
	env.tenantID = tenant.ID

	env.do("POST", "/v1/catalog", env.tenantID, model.CatalogService{
		Vertical: "CHAUFFEUR_POINT_TO_POINT", Name: "Sedan|business",
		BaseMinor: 50000, Currency: "NGN", PerKMMinor: 1000, AutoQuotable: true,
	}, http.StatusCreated, nil)

	var res domain.ResolveResult
	env.do("POST", "/v1/clients/resolve", env.tenantID,
		map[string]string{"phone": "+2348012345678", "name": "Chukwuemeka"}, http.StatusOK, &res)

	var sr model.ServiceRequest
	env.do("POST", "/v1/requests", env.tenantID, map[string]any{
		"client_id": res.Client.ID, "idempotency_key": "sr-ps-order",
		"items": []model.ServiceItem{{
			Vertical:  "CHAUFFEUR_POINT_TO_POINT",
			PickupLat: 6.52, PickupLng: 3.37, DropoffLat: 6.58, DropoffLng: 3.32,
			PickupAt: time.Now().Add(24 * time.Hour).Unix(), Passengers: 1,
		}},
	}, http.StatusCreated, &sr)

	var q model.Quote
	env.do("POST", "/v1/requests/"+sr.ID+"/quote", env.tenantID, nil, http.StatusOK, &q)

	var intent model.PaymentIntent
	env.do("POST", "/v1/payments/links", env.tenantID, map[string]string{
		"quote_id": q.ID, "mode": "FULL", "idempotency_key": "pay-ps-order-1",
	}, http.StatusCreated, &intent)

	// Send refund.processed BEFORE capture — falls through unhandled in
	// HandlePaystackWebhook, so it returns 200 (acknowledged) but does nothing.
	refundEvent := []byte(fmt.Sprintf(`{
		"event": "refund.processed",
		"data": {"reference": %q, "metadata": {
			"tenant_id": %q, "quote_id": %q, "intent_id": %q}}}`,
		intent.ID, env.tenantID, q.ID, intent.ID))
	req, _ := http.NewRequest("POST", srv.URL+"/v1/payments/paystack/webhook", bytes.NewReader(refundEvent))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-paystack-signature", paystackHeader(paystackTestSecret, refundEvent))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("refund before capture: got %d", resp.StatusCode)
	}

	// Intent must still be LINK_SENT.
	var got model.PaymentIntent
	env.do("GET", "/v1/payments/intents/"+intent.ID, env.tenantID, nil, http.StatusOK, &got)
	if got.State != "LINK_SENT" {
		t.Fatalf("expected LINK_SENT after premature refund webhook, got %s", got.State)
	}

	// No ledger postings yet.
	var postings []model.LedgerPosting
	env.do("GET", "/v1/payments/postings", env.tenantID, nil, http.StatusOK, &postings)
	if len(postings) != 0 {
		t.Fatalf("expected 0 postings, got %d", len(postings))
	}
}

package server_test

// Audit BUG-02: an operator could confirm an unpaid quote straight into a
// booking, and could mark any payment captured through the generic webhook.

import (
	"context"
	"net/http"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/model"
)

func quoteForTest(t *testing.T, env *testEnv, idem string) model.Quote {
	t.Helper()
	env.do("POST", "/v1/catalog", env.tenantID, map[string]any{
		"vertical": "CHAUFFEUR_POINT_TO_POINT", "name": "Sedan|" + idem,
		"base_minor": 9000, "currency": "EUR", "per_km_minor": 0,
		"auto_quotable": true, "active": true,
	}, http.StatusCreated, nil)
	var res domain.ResolveResult
	env.do("POST", "/v1/clients/resolve", env.tenantID, map[string]string{"phone": "+31611110000", "name": "Ada"}, http.StatusOK, &res)
	var sr model.ServiceRequest
	env.do("POST", "/v1/requests", env.tenantID, map[string]any{
		"client_id": res.Client.ID, "idempotency_key": idem,
		"items": []map[string]any{{"vertical": "CHAUFFEUR_POINT_TO_POINT", "pickup_address": "AMS",
			"dropoff_address": "Dam", "pickup_at": time.Now().Add(48 * time.Hour).Unix(), "passengers": 1}},
	}, http.StatusCreated, &sr)
	var q model.Quote
	env.do("POST", "/v1/requests/"+sr.ID+"/quote", env.tenantID, nil, http.StatusOK, &q)
	return q
}

func TestOperatorConfirmNeedsPayment(t *testing.T) {
	env := newEnv(t)
	q := quoteForTest(t, env, "bug02-unpaid")

	// Unpaid: refused, and no booking appears.
	env.do("POST", "/v1/quotes/"+q.ID+"/confirm", env.tenantID, nil, http.StatusConflict, nil)
	// A payment link alone (not captured) is still not enough.
	var intent model.PaymentIntent
	env.do("POST", "/v1/payments/links", env.tenantID, map[string]any{"quote_id": q.ID, "mode": "FULL", "idempotency_key": "bug02-link"}, http.StatusCreated, &intent)
	env.do("POST", "/v1/quotes/"+q.ID+"/confirm", env.tenantID, nil, http.StatusConflict, nil)
	var rows []domain.DispatchBooking
	env.do("GET", "/v1/bookings", env.tenantID, nil, http.StatusOK, &rows)
	if len(rows) != 0 {
		t.Fatalf("unpaid quote was booked: %d rows", len(rows))
	}

	// Paid: capture books it, and the operator confirm returns that booking.
	env.do("POST", "/v1/payments/sandbox/"+intent.ID+"/capture", env.tenantID, nil, http.StatusOK, nil)
	var b model.Booking
	env.do("POST", "/v1/quotes/"+q.ID+"/confirm", env.tenantID, nil, http.StatusCreated, &b)
	if b.QuoteID != q.ID || b.State != "CONFIRMED" {
		t.Fatalf("booking after payment: %+v", b)
	}
	env.do("GET", "/v1/bookings", env.tenantID, nil, http.StatusOK, &rows)
	if len(rows) != 1 {
		t.Fatalf("booked %d times", len(rows))
	}
}

func TestGenericWebhookOnlyMovesSandboxPayments(t *testing.T) {
	env := newEnv(t)
	q := quoteForTest(t, env, "bug02-webhook")
	real := &model.PaymentIntent{
		ID: domain.NewID(), TenantID: env.tenantID, QuoteID: q.ID, Mode: "FULL",
		AmountMinor: q.TotalMinor, Currency: q.Currency, PSP: "paystack",
		State: "LINK_SENT", IdempotencyKey: "bug02-real",
	}
	if err := env.svc.Store.Payments().CreateIntent(context.Background(), real); err != nil {
		t.Fatal(err)
	}
	// A staff token cannot mark a real provider's payment captured.
	env.do("POST", "/v1/payments/webhooks/paystack", env.tenantID, map[string]string{
		"intent_id": real.ID, "event": "payment.captured", "psp_ref": "forged",
	}, http.StatusForbidden, nil)
	got, err := env.svc.Store.Payments().GetIntent(context.Background(), env.tenantID, real.ID)
	if err != nil || got.State != "LINK_SENT" {
		t.Fatalf("real intent changed: %+v %v", got, err)
	}
	env.do("POST", "/v1/quotes/"+q.ID+"/confirm", env.tenantID, nil, http.StatusConflict, nil)
}

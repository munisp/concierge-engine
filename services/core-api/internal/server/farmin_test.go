package server_test

// Farm-in routes (Phase AG): 503 when the seam is unwired (never pretend
// demand was farmed), happy path + idempotent replay + live status when
// wired, and the vertical fence over HTTP.

import (
	"context"
	"net/http"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/partnerbridge"
)

type fakeFarmBridge struct{}

func (fakeFarmBridge) RequestQuote(ctx context.Context, q *partnerbridge.QuoteRequest) (*partnerbridge.Quote, error) {
	return &partnerbridge.Quote{QuoteID: "q_srv1", AmountMinor: 2450,
		Currency: "EUR", ExpiresAt: "2026-12-12T00:00:00Z", Engine: "rate_engine"}, nil
}

func (fakeFarmBridge) CreateBooking(ctx context.Context, b *partnerbridge.BookingRequest) (*partnerbridge.Booking, error) {
	return &partnerbridge.Booking{BookingID: "bk_srv1", Status: "created",
		Tenant: "lisboa_prime"}, nil
}

func (env *testEnv) makeTransportRequest(t *testing.T, vertical string) model.ServiceRequest {
	t.Helper()
	var res domain.ResolveResult
	env.do("POST", "/v1/clients/resolve", env.tenantID,
		map[string]string{"email": "fi@example.com", "name": "FI"}, http.StatusOK, &res)
	var sr model.ServiceRequest
	env.do("POST", "/v1/requests", env.tenantID, map[string]any{
		"client_id": res.Client.ID, "idempotency_key": "fi-req-" + vertical,
		"items": []model.ServiceItem{{
			Vertical: vertical, PickupAddress: "R. Augusta 120",
			DropoffAddress: "LIS Airport",
			PickupAt:       time.Now().Add(24 * time.Hour).Unix(), Passengers: 2,
		}},
	}, http.StatusCreated, &sr)
	return sr
}

func TestFarmInUnwiredIsHonest503(t *testing.T) {
	env := newEnv(t)
	sr := env.makeTransportRequest(t, "CHAUFFEUR_POINT_TO_POINT")
	env.do("POST", "/v1/requests/"+sr.ID+"/farm-in", env.tenantID,
		map[string]any{"item_id": sr.Items[0].ID}, http.StatusServiceUnavailable, nil)
	env.do("GET", "/v1/requests/"+sr.ID+"/farm-ins", env.tenantID,
		nil, http.StatusServiceUnavailable, nil)
}

func TestFarmInHappyPathAndStatus(t *testing.T) {
	env := newEnv(t)
	farmIn, err := domain.NewFarmInService(fakeFarmBridge{}, "PT",
		partnerbridge.NewMapProjectionStore())
	if err != nil {
		t.Fatal(err)
	}
	env.svc.FarmIn = farmIn

	sr := env.makeTransportRequest(t, "CHAUFFEUR_POINT_TO_POINT")
	var rec domain.FarmInRecord
	env.do("POST", "/v1/requests/"+sr.ID+"/farm-in", env.tenantID,
		map[string]any{"item_id": sr.Items[0].ID}, http.StatusCreated, &rec)
	if rec.BookingID != "bk_srv1" || rec.AmountMinor != 2450 || rec.Currency != "EUR" {
		t.Fatalf("bad farm-in record: %+v", rec)
	}

	// replay: same item returns the same booking (never double-farms)
	var rec2 domain.FarmInRecord
	env.do("POST", "/v1/requests/"+sr.ID+"/farm-in", env.tenantID,
		map[string]any{"item_id": sr.Items[0].ID}, http.StatusCreated, &rec2)
	if rec2.BookingID != rec.BookingID {
		t.Fatalf("replay farmed a new booking: %s vs %s", rec2.BookingID, rec.BookingID)
	}

	var views []*domain.FarmInView
	env.do("GET", "/v1/requests/"+sr.ID+"/farm-ins", env.tenantID,
		nil, http.StatusOK, &views)
	if len(views) != 1 || views[0].Status != "created" {
		t.Fatalf("status must be honest pre-event 'created': %+v", views)
	}
}

func TestFarmInVerticalFenceOverHTTP(t *testing.T) {
	env := newEnv(t)
	farmIn, _ := domain.NewFarmInService(fakeFarmBridge{}, "PT",
		partnerbridge.NewMapProjectionStore())
	env.svc.FarmIn = farmIn
	sr := env.makeTransportRequest(t, "RESTAURANT")
	var res map[string]any
	env.do("POST", "/v1/requests/"+sr.ID+"/farm-in", env.tenantID,
		map[string]any{"item_id": sr.Items[0].ID}, http.StatusBadRequest, &res)
	if got, _ := res["error"].(string); got == "" {
		t.Fatalf("fence must explain itself: %v", res)
	}
}

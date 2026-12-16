package server_test

import (
	"net/http"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/model"
)

// Paying a sandbox link confirms the booking, and the booking shows on the
// dispatch desk with its trip details until it is assigned.
func TestSandboxPaymentConfirmsBookingForDispatch(t *testing.T) {
	env := newEnv(t)
	env.do("POST", "/v1/catalog", env.tenantID, model.CatalogService{
		Vertical: "CHAUFFEUR_POINT_TO_POINT", Name: "Business Sedan|business",
		BaseMinor: 9500, Currency: "EUR", PerKMMinor: 350, AutoQuotable: true,
	}, http.StatusCreated, nil)
	var res domain.ResolveResult
	env.do("POST", "/v1/clients/resolve", env.tenantID,
		map[string]string{"phone": "+2348030000001", "name": "Ada Okafor"}, http.StatusOK, &res)
	var sr model.ServiceRequest
	env.do("POST", "/v1/requests", env.tenantID, map[string]any{
		"client_id": res.Client.ID, "idempotency_key": "desk-1",
		"items": []model.ServiceItem{{
			Vertical: "CHAUFFEUR_POINT_TO_POINT", VehicleClass: "business",
			PickupAddress: "AMS Schiphol", PickupLat: 52.3105, PickupLng: 4.7683,
			DropoffAddress: "Herengracht 1, Amsterdam", DropoffLat: 52.3676, DropoffLng: 4.9041,
			PickupAt: time.Now().Add(24 * time.Hour).Unix(), Passengers: 1,
		}},
	}, http.StatusCreated, &sr)
	var q model.Quote
	env.do("POST", "/v1/requests/"+sr.ID+"/quote", env.tenantID, nil, http.StatusOK, &q)
	var intent model.PaymentIntent
	env.do("POST", "/v1/payments/links", env.tenantID, map[string]any{
		"quote_id": q.ID, "mode": "FULL", "idempotency_key": "desk-pay-1",
	}, http.StatusCreated, &intent)
	if intent.PSP != "sandbox" {
		t.Fatalf("test env should use the sandbox PSP, got %q", intent.PSP)
	}

	// nothing booked yet
	var rows []domain.DispatchBooking
	env.do("GET", "/v1/bookings", env.tenantID, nil, http.StatusOK, &rows)
	if len(rows) != 0 {
		t.Fatalf("no booking before payment, got %d", len(rows))
	}

	var paid map[string]any
	env.do("POST", "/v1/payments/sandbox/"+intent.ID+"/capture", env.tenantID, nil, http.StatusOK, &paid)
	if paid["booking_id"] == nil || paid["booking_id"] == "" {
		t.Fatalf("capture should confirm the booking: %+v", paid)
	}
	// paying twice is harmless and does not book twice
	env.do("POST", "/v1/payments/sandbox/"+intent.ID+"/capture", env.tenantID, nil, http.StatusOK, nil)

	env.do("GET", "/v1/bookings", env.tenantID, nil, http.StatusOK, &rows)
	if len(rows) != 1 {
		t.Fatalf("one booking expected, got %d", len(rows))
	}
	b := rows[0]
	if b.ID != paid["booking_id"] || b.ClientName != "Ada Okafor" || b.PickupAddress != "AMS Schiphol" ||
		b.TotalMinor != q.TotalMinor || b.AssignmentID != "" || b.RequestID != sr.ID ||
		b.ItemID != sr.Items[0].ID || b.LiveryOS != nil {
		t.Fatalf("desk row: %+v", b)
	}

	// once assigned, the desk shows the assignment
	var car model.FleetResource
	env.do("POST", "/v1/dispatch/fleet", env.tenantID, map[string]any{"kind": "sedan", "label": "Mercedes E"}, http.StatusCreated, &car)
	var a model.Assignment
	env.do("POST", "/v1/dispatch/assignments", env.tenantID, map[string]any{"booking_id": b.ID, "fleet_resource_id": car.ID}, http.StatusCreated, &a)
	env.do("GET", "/v1/bookings", env.tenantID, nil, http.StatusOK, &rows)
	if rows[0].AssignmentID != a.ID || rows[0].AssignmentStatus == "" {
		t.Fatalf("assignment not shown: %+v", rows[0])
	}
}

// An operator confirm before capture is refused; capture then books exactly once.
func TestCaptureAfterManualConfirmBooksOnce(t *testing.T) {
	env := newEnv(t)
	env.do("POST", "/v1/catalog", env.tenantID, model.CatalogService{
		Vertical: "CHAUFFEUR_POINT_TO_POINT", Name: "Business Sedan|business",
		BaseMinor: 9500, Currency: "EUR", PerKMMinor: 350, AutoQuotable: true,
	}, http.StatusCreated, nil)
	var res domain.ResolveResult
	env.do("POST", "/v1/clients/resolve", env.tenantID, map[string]string{"phone": "+2348030000002", "name": "Bola"}, http.StatusOK, &res)
	var sr model.ServiceRequest
	env.do("POST", "/v1/requests", env.tenantID, map[string]any{
		"client_id": res.Client.ID, "idempotency_key": "desk-2",
		"items": []model.ServiceItem{{Vertical: "CHAUFFEUR_POINT_TO_POINT", VehicleClass: "business",
			PickupAddress: "AMS Schiphol", PickupLat: 52.3105, PickupLng: 4.7683,
			DropoffAddress: "Herengracht 1, Amsterdam", DropoffLat: 52.3676, DropoffLng: 4.9041,
			PickupAt: time.Now().Add(24 * time.Hour).Unix(), Passengers: 1}},
	}, http.StatusCreated, &sr)
	var q model.Quote
	env.do("POST", "/v1/requests/"+sr.ID+"/quote", env.tenantID, nil, http.StatusOK, &q)
	var intent model.PaymentIntent
	env.do("POST", "/v1/payments/links", env.tenantID, map[string]any{"quote_id": q.ID, "mode": "FULL", "idempotency_key": "desk-pay-2"}, http.StatusCreated, &intent)
	// An operator can no longer confirm before the money is in (BUG-02)...
	env.do("POST", "/v1/quotes/"+q.ID+"/confirm", env.tenantID, nil, http.StatusConflict, nil)
	env.do("POST", "/v1/payments/sandbox/"+intent.ID+"/capture", env.tenantID, nil, http.StatusOK, nil)
	// ...and a confirm after capture is a replay of the booking capture made.
	env.do("POST", "/v1/quotes/"+q.ID+"/confirm", env.tenantID, nil, http.StatusCreated, nil)
	var rows []domain.DispatchBooking
	env.do("GET", "/v1/bookings", env.tenantID, nil, http.StatusOK, &rows)
	if len(rows) != 1 {
		t.Fatalf("booked %d times", len(rows))
	}
}

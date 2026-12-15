package server_test

// 2026-12-15 vetting rules over HTTP: a partner desk whose partner is not
// VETTED can sign in and look, but not book; chauffeurs are vetted through
// their own route, which validates its body and its id.

import (
	"net/http"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestPartnerDeskNeedsVetting(t *testing.T) {
	env, svc := siteEnvWithService(t)
	hotel, secret := deskPartner(t, env, "Hotel Ainda Não", true, 38.7155, -9.1415)
	env.do("PUT", "/v1/partners/"+hotel.ID+"/status", env.tenantID, map[string]any{"status": "PENDING"}, http.StatusOK, nil)

	var me struct {
		CanBook bool   `json:"can_book"`
		Status  string `json:"status"`
	}
	env.doBearer("GET", "/v1/partner/me", secret, nil, http.StatusOK, &me)
	if me.CanBook || me.Status != "PENDING" {
		t.Fatalf("pending desk me: %+v", me)
	}

	lisbon, _ := time.LoadLocation("Europe/Lisbon")
	booking := map[string]any{
		"guest_name": "Ana Reis", "guest_phone": "+351 912 345 678", "from_here": true, "dropoff": "Lisbon Airport",
		"date": time.Now().In(lisbon).AddDate(0, 0, 4).Format("2006-01-02"), "time": "09:00",
		"passengers": 1, "service_id": svc.ID, "idempotency_key": "pending-1",
	}
	var refused struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	env.doBearer("POST", "/v1/partner/bookings", secret, booking, http.StatusForbidden, &refused)
	if refused.Error.Code != "not_vetted" {
		t.Fatalf("pending desk booking: %+v", refused)
	}

	// Approved → books.
	env.do("PUT", "/v1/partners/"+hotel.ID+"/status", env.tenantID, map[string]any{"status": "VETTED"}, http.StatusOK, nil)
	env.doBearer("GET", "/v1/partner/me", secret, nil, http.StatusOK, &me)
	if !me.CanBook {
		t.Fatalf("vetted desk me: %+v", me)
	}
	env.doBearer("POST", "/v1/partner/bookings", secret, booking, http.StatusCreated, nil)

	// Suspended again → refused again.
	env.do("PUT", "/v1/partners/"+hotel.ID+"/status", env.tenantID, map[string]any{"status": "SUSPENDED"}, http.StatusOK, nil)
	booking["idempotency_key"] = "pending-2"
	env.doBearer("POST", "/v1/partner/bookings", secret, booking, http.StatusForbidden, nil)
}

func TestCrewVettingRoute(t *testing.T) {
	env := newEnv(t)
	var c model.CrewMember
	env.do("POST", "/v1/dispatch/crew", env.tenantID, map[string]any{"full_name": "Joana Lopes", "vetted": true}, http.StatusCreated, &c)
	if c.Vetted {
		t.Fatal("create must not vet")
	}
	env.do("PUT", "/v1/dispatch/crew/"+c.ID+"/vetting", env.tenantID, map[string]any{}, http.StatusUnprocessableEntity, nil)
	env.do("PUT", "/v1/dispatch/crew/00000000-0000-0000-0000-000000000000/vetting", env.tenantID, map[string]any{"vetted": true}, http.StatusNotFound, nil)
	env.do("PUT", "/v1/dispatch/crew/"+c.ID+"/vetting", env.tenantID, map[string]any{"vetted": true}, http.StatusOK, &c)
	if !c.Vetted {
		t.Fatalf("vetting not saved: %+v", c)
	}
	var crew []model.CrewMember
	env.do("GET", "/v1/dispatch/crew", env.tenantID, nil, http.StatusOK, &crew)
	if len(crew) != 1 || !crew[0].Vetted {
		t.Fatalf("list: %+v", crew)
	}
}

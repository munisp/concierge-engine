package server_test

// Regression tests for the QA audit fixes of 16 Dec 2026 (BUG-04, 07, 13, 14).

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/model"
)

// BUG-04: a public form with someone else's phone number makes a new client and
// flags the shared number; the number's owner keeps their record and lookups.
func TestPublicFormDoesNotFileUnderAStranger(t *testing.T) {
	env, svc := siteEnvWithService(t)
	var owner domain.ResolveResult
	env.do("POST", "/v1/clients/resolve", env.tenantID,
		map[string]string{"phone": "+351 912 000 111", "name": "Ada Okafor"}, http.StatusOK, &owner)

	if status, body := postForm(t, env.server.URL, "/site/taylor/request", goodForm(svc.ID)); status != http.StatusOK {
		t.Fatalf("submit: %d %s", status, body)
	}
	var rows []struct {
		ClientID          string `json:"client_id"`
		ClientName        string `json:"client_name"`
		SharedContactName string `json:"shared_contact_name"`
		SharedContactID   string `json:"shared_contact_client_id"`
	}
	env.do("GET", "/v1/requests/open", env.tenantID, nil, http.StatusOK, &rows)
	if len(rows) != 1 {
		t.Fatalf("want 1 open request, got %+v", rows)
	}
	r := rows[0]
	if r.ClientName != "Inês Carvalho" || r.SharedContactName != "Ada Okafor" || r.SharedContactID != owner.Client.ID {
		t.Fatalf("request must be filed under the visitor and flag the shared number: %+v", r)
	}

	// The number's owner still resolves to their own record (oldest first).
	var again domain.ResolveResult
	env.do("POST", "/v1/clients/resolve", env.tenantID,
		map[string]string{"phone": "+351 912 000 111"}, http.StatusOK, &again)
	if again.Client.ID != owner.Client.ID {
		t.Fatalf("phone lookup moved off the original owner: got %s want %s", again.Client.ID, owner.Client.ID)
	}

	// Same name (accents and case ignored, first name only) is the same person.
	form := goodForm(svc.ID)
	form.Set("name", "ada")
	form.Set("pickup", "Ritz Lisbon")
	if status, body := postForm(t, env.server.URL, "/site/taylor/request", form); status != http.StatusOK {
		t.Fatalf("submit 2: %d %s", status, body)
	}
	rows = nil // decoding into a reused slice would keep the old rows' fields
	env.do("GET", "/v1/requests/open", env.tenantID, nil, http.StatusOK, &rows)
	found := false
	for _, x := range rows {
		if x.ClientName == "Ada Okafor" && x.SharedContactName == "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("matching name should file under the owner: %+v", rows)
	}
}

// BUG-14: a request without a quote yet (CAPTURING) is on the open queue too.
func TestOpenQueueIncludesUnpricedRequests(t *testing.T) {
	env := newEnv(t)
	var res domain.ResolveResult
	env.do("POST", "/v1/clients/resolve", env.tenantID,
		map[string]string{"phone": "+351 913 000 222", "name": "Rui Costa"}, http.StatusOK, &res)
	var sr model.ServiceRequest
	env.do("POST", "/v1/requests", env.tenantID, map[string]any{
		"client_id": res.Client.ID, "idempotency_key": "unpriced-1",
		"items": []model.ServiceItem{{Vertical: "CHAUFFEUR_POINT_TO_POINT", PickupAddress: "Porto",
			PickupAt: time.Now().Add(48 * time.Hour).Unix(), Passengers: 1}},
	}, http.StatusCreated, &sr)
	var rows []openRow
	env.do("GET", "/v1/requests/open", env.tenantID, nil, http.StatusOK, &rows)
	if len(rows) != 1 || rows[0].RequestID != sr.ID || rows[0].QuoteID != "" {
		t.Fatalf("unpriced request should be open with no quote: %+v", rows)
	}
	// Staff close it: it leaves the queue.
	env.do("POST", "/v1/requests/"+sr.ID+"/transition", env.tenantID, map[string]string{"to": "CANCELLED"}, http.StatusOK, nil)
	rows = nil
	env.do("GET", "/v1/requests/open", env.tenantID, nil, http.StatusOK, &rows)
	if len(rows) != 0 {
		t.Fatalf("closed request still open: %+v", rows)
	}
}

// BUG-07: every site has a privacy and a contact page, linked from the footer.
func TestSitePrivacyAndContactPages(t *testing.T) {
	env, _ := siteEnvWithService(t)
	for path, wants := range map[string][]string{
		"/site/taylor/privacy": {"<h1>Privacy</h1>", "What we collect", "/site/taylor/contact"},
		"/site/taylor/contact": {"<h1>Contact</h1>", "/site/taylor/request", "/site/taylor/privacy"},
		"/site/taylor/":        {"/site/taylor/privacy", "/site/taylor/contact"},
		"/site/taylor/request": {"/site/taylor/privacy", "/site/taylor/contact"},
	} {
		status, _, body := getHost(t, env.server.URL, path, "", "", "")
		if status != http.StatusOK {
			t.Fatalf("%s: %d", path, status)
		}
		for _, w := range wants {
			if !strings.Contains(body, w) {
				t.Fatalf("%s missing %q", path, w)
			}
		}
	}
}

// BUG-13 / BUG-15: the first review is 201; sending it again returns the same review with 200.
func TestTrackReviewOncePerTrip(t *testing.T) {
	env := newEnv(t)
	env.do("POST", "/v1/catalog", env.tenantID, model.CatalogService{
		Vertical: "CHAUFFEUR_POINT_TO_POINT", Name: "Business Sedan|business",
		BaseMinor: 9500, Currency: "EUR", PerKMMinor: 350, AutoQuotable: true,
	}, http.StatusCreated, nil)
	var res domain.ResolveResult
	env.do("POST", "/v1/clients/resolve", env.tenantID,
		map[string]string{"phone": "+2348030000009", "name": "Bola Ade"}, http.StatusOK, &res)
	var sr model.ServiceRequest
	env.do("POST", "/v1/requests", env.tenantID, map[string]any{
		"client_id": res.Client.ID, "idempotency_key": "review-1",
		"items": []model.ServiceItem{{
			Vertical: "CHAUFFEUR_POINT_TO_POINT", VehicleClass: "business",
			PickupAddress: "AMS Schiphol", PickupLat: 52.3105, PickupLng: 4.7683,
			DropoffAddress: "Herengracht 1, Amsterdam", DropoffLat: 52.3676, DropoffLng: 4.9041,
			PickupAt: time.Now().Add(24 * time.Hour).Unix(), Passengers: 1,
		}},
	}, http.StatusCreated, &sr)
	var q model.Quote
	env.do("POST", "/v1/requests/"+sr.ID+"/quote", env.tenantID, nil, http.StatusOK, &q)
	env.pay(q.ID)
	var rows []domain.DispatchBooking
	env.do("GET", "/v1/bookings", env.tenantID, nil, http.StatusOK, &rows)
	if len(rows) != 1 {
		t.Fatalf("want 1 booking, got %d", len(rows))
	}
	var car model.FleetResource
	env.do("POST", "/v1/dispatch/fleet", env.tenantID, map[string]any{"kind": "sedan", "label": "Mercedes E"}, http.StatusCreated, &car)
	var a model.Assignment
	env.do("POST", "/v1/dispatch/assignments", env.tenantID, map[string]any{"booking_id": rows[0].ID, "fleet_resource_id": car.ID}, http.StatusCreated, &a)
	var link struct {
		Token string `json:"token"`
	}
	env.do("POST", "/v1/dispatch/assignments/"+a.ID+"/track-link", env.tenantID, nil, http.StatusOK, &link)

	var first, second struct {
		ID     string `json:"id"`
		Rating int    `json:"rating"`
	}
	env.do("POST", "/v1/track/"+link.Token+"/review", "", map[string]any{"rating": 5, "text": "Great"}, http.StatusCreated, &first)
	env.do("POST", "/v1/track/"+link.Token+"/review", "", map[string]any{"rating": 1}, http.StatusOK, &second)
	if first.ID == "" || second.ID != first.ID || second.Rating != 5 {
		t.Fatalf("second send must return the first review: %+v vs %+v", first, second)
	}
}

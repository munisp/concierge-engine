// Phase ML domain tests: fraud gate on payment intents, demand hints in
// matching, fail-open behavior, shadow mode, and cache semantics.
package domain

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/ml"
	"concierge-engine/services/core-api/internal/model"
)

// fakeMLServer returns an httptest server that responds to /ml/score/{fraud,demand}
// with configurable scores.
func fakeMLServer(t *testing.T, fraudScore, demandScore float64, shadow bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ml/score/fraud":
			resp := map[string]any{
				"predictions":     []float64{fraudScore},
				"model_version":   "fraud-v1",
				"data_provenance": "synth",
				"shadow":          shadow,
			}
			if shadow {
				resp["shadow_scores"] = []float64{fraudScore + 0.05}
				resp["shadow_version"] = "fraud-v2"
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		case "/ml/score/demand":
			resp := map[string]any{
				"predictions":     []float64{demandScore},
				"model_version":   "demand-v1",
				"data_provenance": "synth",
				"shadow":          false,
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		default:
			http.NotFound(w, r)
		}
	}))
}

func fakeMLServer503(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "no production model"})
	}))
}

func fakeMLServerSlow(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
}

// setupBookingWithRequest seeds a tenant, client, catalog, request, quote,
// booking, and crew so we can test both fraud gate and matching.
func setupBookingWithRequest(t *testing.T, s *Services, tenantID, clientID string) *model.Booking {
	t.Helper()
	ctx := context.Background()
	if _, err := s.Catalog.Add(ctx, &model.CatalogService{
		TenantID: tenantID, Vertical: "CHAUFFEUR_POINT_TO_POINT", Name: "Sedan|business",
		BaseMinor: 9000, Currency: "EUR", PerKMMinor: 250, AutoQuotable: true, Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	sr, err := s.Booking.CreateRequest(ctx, &model.ServiceRequest{
		TenantID: tenantID, ClientID: clientID, IdempotencyKey: "ml-req-"+NewID()[:8],
		Items: []model.ServiceItem{{
			Vertical: "CHAUFFEUR_POINT_TO_POINT", PickupAddress: "A", DropoffAddress: "B",
			PickupLat: 52.37, PickupLng: 4.90, DropoffLat: 52.31, DropoffLng: 4.76,
			PickupAt: s.Now().Add(2 * time.Hour).Unix(), Passengers: 1,
			Attributes: map[string]string{"zone_id": "zone-1"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	q, instant, err := s.Booking.QuoteRequest(ctx, tenantID, sr.ID)
	if err != nil || !instant {
		t.Fatalf("quote: %v instant=%v", err, instant)
	}
	b, err := s.Booking.Confirm(ctx, tenantID, q.ID)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFraudGatePass(t *testing.T) {
	srv := fakeMLServer(t, 0.5, 0, false)
	defer srv.Close()

	s := testServices(t, Deps{MLURL: srv.URL})
	ctx := context.Background()
	ten := seedTenant(t, s)
	cl := outreachClient(t, s, ten, "+971500000100", false)
	book := setupBookingWithRequest(t, s, ten, cl)

	q, err := s.Store.Quotes().Get(ctx, ten, book.QuoteID)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := s.Payments.CreatePaymentLinkV2(ctx, ten, CreatePaymentLinkInput{
		QuoteID: q.ID, Mode: "FULL", IdempotencyKey: "ml-fraud-pass-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if intent.State != "LINK_SENT" {
		t.Fatalf("state: want LINK_SENT, got %s", intent.State)
	}
	if intent.FraudStatus != "pass" {
		t.Fatalf("fraud_status: want pass, got %s", intent.FraudStatus)
	}
	if intent.FraudScore != 0.5 {
		t.Fatalf("fraud_score: want 0.5, got %f", intent.FraudScore)
	}
	if intent.FraudModelVersion != "fraud-v1" {
		t.Fatalf("model_version: want fraud-v1, got %s", intent.FraudModelVersion)
	}
}

func TestFraudGateFlagged(t *testing.T) {
	srv := fakeMLServer(t, 0.75, 0, false)
	defer srv.Close()

	s := testServices(t, Deps{MLURL: srv.URL})
	ctx := context.Background()
	ten := seedTenant(t, s)
	cl := outreachClient(t, s, ten, "+971500000101", false)
	book := setupBookingWithRequest(t, s, ten, cl)

	q, err := s.Store.Quotes().Get(ctx, ten, book.QuoteID)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := s.Payments.CreatePaymentLinkV2(ctx, ten, CreatePaymentLinkInput{
		QuoteID: q.ID, Mode: "FULL", IdempotencyKey: "ml-fraud-flag-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if intent.State != "LINK_SENT" {
		t.Fatalf("state: want LINK_SENT, got %s", intent.State)
	}
	if intent.FraudStatus != "flagged" {
		t.Fatalf("fraud_status: want flagged, got %s", intent.FraudStatus)
	}
	if intent.FraudScore != 0.75 {
		t.Fatalf("fraud_score: want 0.75, got %f", intent.FraudScore)
	}
	// Outbox event should have been emitted.
	if n := outboxHas(t, s, "payment.fraud_flagged"); n != 1 {
		t.Fatalf("expected 1 fraud_flagged outbox event, got %d", n)
	}
}

func TestFraudGateReview(t *testing.T) {
	srv := fakeMLServer(t, 0.95, 0, false)
	defer srv.Close()

	s := testServices(t, Deps{MLURL: srv.URL})
	ctx := context.Background()
	ten := seedTenant(t, s)
	cl := outreachClient(t, s, ten, "+971500000102", false)
	book := setupBookingWithRequest(t, s, ten, cl)

	q, err := s.Store.Quotes().Get(ctx, ten, book.QuoteID)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := s.Payments.CreatePaymentLinkV2(ctx, ten, CreatePaymentLinkInput{
		QuoteID: q.ID, Mode: "FULL", IdempotencyKey: "ml-fraud-review-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if intent.State != "FRAUD_REVIEW" {
		t.Fatalf("state: want FRAUD_REVIEW, got %s", intent.State)
	}
	if intent.FraudStatus != "review" {
		t.Fatalf("fraud_status: want review, got %s", intent.FraudStatus)
	}
}

func TestFraudGateFailOpenOn503(t *testing.T) {
	srv := fakeMLServer503(t)
	defer srv.Close()

	s := testServices(t, Deps{MLURL: srv.URL})
	ctx := context.Background()
	ten := seedTenant(t, s)
	cl := outreachClient(t, s, ten, "+971500000103", false)
	book := setupBookingWithRequest(t, s, ten, cl)

	q, err := s.Store.Quotes().Get(ctx, ten, book.QuoteID)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := s.Payments.CreatePaymentLinkV2(ctx, ten, CreatePaymentLinkInput{
		QuoteID: q.ID, Mode: "FULL", IdempotencyKey: "ml-fraud-503-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if intent.State != "LINK_SENT" {
		t.Fatalf("state: want LINK_SENT, got %s", intent.State)
	}
	if intent.FraudStatus != "ml_unavailable" {
		t.Fatalf("fraud_status: want ml_unavailable, got %s", intent.FraudStatus)
	}
}

func TestFraudGateFailOpenOnTimeout(t *testing.T) {
	srv := fakeMLServerSlow(t)
	defer srv.Close()

	// Inject a short-timeout ML client so the slow server trips it.
	s := testServices(t, Deps{MLURL: srv.URL})
	s.ML = ml.NewClient(srv.URL, ml.WithTimeout(50*time.Millisecond))

	ctx := context.Background()
	ten := seedTenant(t, s)
	cl := outreachClient(t, s, ten, "+971500000104", false)
	book := setupBookingWithRequest(t, s, ten, cl)

	q, err := s.Store.Quotes().Get(ctx, ten, book.QuoteID)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := s.Payments.CreatePaymentLinkV2(ctx, ten, CreatePaymentLinkInput{
		QuoteID: q.ID, Mode: "FULL", IdempotencyKey: "ml-fraud-to-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if intent.State != "LINK_SENT" {
		t.Fatalf("state: want LINK_SENT, got %s", intent.State)
	}
	if intent.FraudStatus != "ml_unavailable" {
		t.Fatalf("fraud_status: want ml_unavailable, got %s", intent.FraudStatus)
	}
}

func TestFraudGateUnavailableConfig(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	ten := seedTenant(t, s)
	cl := outreachClient(t, s, ten, "+971500000105", false)
	book := setupBookingWithRequest(t, s, ten, cl)

	q, err := s.Store.Quotes().Get(ctx, ten, book.QuoteID)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := s.Payments.CreatePaymentLinkV2(ctx, ten, CreatePaymentLinkInput{
		QuoteID: q.ID, Mode: "FULL", IdempotencyKey: "ml-fraud-none-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if intent.State != "LINK_SENT" {
		t.Fatalf("state: want LINK_SENT, got %s", intent.State)
	}
	if intent.FraudStatus != "ml_unavailable" {
		t.Fatalf("fraud_status: want ml_unavailable, got %s", intent.FraudStatus)
	}
}

func TestFraudGateShadowNeverActs(t *testing.T) {
	srv := fakeMLServer(t, 0.95, 0, true) // shadow=true, score=0.95 would normally trigger review
	defer srv.Close()

	s := testServices(t, Deps{MLURL: srv.URL})
	ctx := context.Background()
	ten := seedTenant(t, s)
	cl := outreachClient(t, s, ten, "+971500000106", false)
	book := setupBookingWithRequest(t, s, ten, cl)

	q, err := s.Store.Quotes().Get(ctx, ten, book.QuoteID)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := s.Payments.CreatePaymentLinkV2(ctx, ten, CreatePaymentLinkInput{
		QuoteID: q.ID, Mode: "FULL", IdempotencyKey: "ml-fraud-shad-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Shadow mode must NOT change state even though score >= 0.9.
	if intent.State != "LINK_SENT" {
		t.Fatalf("state: want LINK_SENT, got %s", intent.State)
	}
	if intent.FraudStatus != "pass" {
		t.Fatalf("fraud_status: want pass (shadow), got %s", intent.FraudStatus)
	}
	if !intent.FraudShadow {
		t.Fatal("expected fraud_shadow=true")
	}
}

func TestDemandHintBoostsMatching(t *testing.T) {
	srv := fakeMLServer(t, 0, 1.5, false)
	defer srv.Close()

	s := testServices(t, Deps{MLURL: srv.URL})
	ctx := context.Background()
	ten := seedTenant(t, s)
	cl := outreachClient(t, s, ten, "+971500000107", false)
	book := setupBookingWithRequest(t, s, ten, cl)

	// Seed a crew member.
	crew := &model.CrewMember{ID: NewID(), TenantID: ten, FullName: "Test Driver", Active: true, Vetted: true, QualityScore: 5}
	if err := s.Store.Dispatch().AddCrewMember(ctx, crew); err != nil {
		t.Fatal(err)
	}

	_, err := s.Dispatch.AssignMatched(ctx, ten, book.ID)
	if err != nil {
		t.Fatal(err)
	}
	assignments, err := s.Store.Dispatch().ListAssignments(ctx, ten)
	if err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 1 {
		t.Fatalf("expected 1 assignment, got %d", len(assignments))
	}
	a := assignments[0]
	if a.DemandBoost != 1.5 {
		t.Fatalf("demand_boost: want 1.5, got %f", a.DemandBoost)
	}
	if a.DemandProvenance != "demand-v1" {
		t.Fatalf("demand_provenance: want demand-v1, got %s", a.DemandProvenance)
	}
	// Score should include the demand boost (1.5*10 = 15 points).
	if a.MatchScore < 15 {
		t.Fatalf("match_score should include demand boost, got %d", a.MatchScore)
	}
}

func TestDemandCacheHit(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ml/score/demand" {
			calls++
		}
		resp := map[string]any{
			"predictions":     []float64{1.2},
			"model_version":   "demand-v1",
			"data_provenance": "synth",
			"shadow":          false,
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	s := testServices(t, Deps{MLURL: srv.URL})
	ctx := context.Background()
	ten := seedTenant(t, s)
	cl := outreachClient(t, s, ten, "+971500000108", false)
	book := setupBookingWithRequest(t, s, ten, cl)

	crew := &model.CrewMember{ID: NewID(), TenantID: ten, FullName: "Test Driver", Active: true, Vetted: true}
	if err := s.Store.Dispatch().AddCrewMember(ctx, crew); err != nil {
		t.Fatal(err)
	}

	// First assignment should call the ML server.
	a1, err := s.Dispatch.AssignMatched(ctx, ten, book.ID)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 demand call, got %d", calls)
	}
	// Cancel the first assignment so the second does not conflict.
	if err := s.Dispatch.UpdateStatus(ctx, ten, a1.ID, "CANCELLED_TRIP"); err != nil {
		t.Fatal(err)
	}

	// Create another booking with the same zone+hour and assign again.
	book2 := setupBookingWithRequest(t, s, ten, cl)
	_, err = s.Dispatch.AssignMatched(ctx, ten, book2.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Cache hit: still only 1 call.
	if calls != 1 {
		t.Fatalf("expected 1 demand call (cache hit), got %d", calls)
	}
}

func TestDemandHintFailOpen(t *testing.T) {
	srv := fakeMLServer503(t)
	defer srv.Close()

	s := testServices(t, Deps{MLURL: srv.URL})
	ctx := context.Background()
	ten := seedTenant(t, s)
	cl := outreachClient(t, s, ten, "+971500000109", false)
	book := setupBookingWithRequest(t, s, ten, cl)

	crew := &model.CrewMember{ID: NewID(), TenantID: ten, FullName: "Test Driver", Active: true, Vetted: true}
	if err := s.Store.Dispatch().AddCrewMember(ctx, crew); err != nil {
		t.Fatal(err)
	}

	_, err := s.Dispatch.AssignMatched(ctx, ten, book.ID)
	if err != nil {
		t.Fatal(err)
	}
	assignments, err := s.Store.Dispatch().ListAssignments(ctx, ten)
	if err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 1 {
		t.Fatalf("expected 1 assignment, got %d", len(assignments))
	}
	a := assignments[0]
	if a.DemandBoost != 0 {
		t.Fatalf("demand_boost: want 0, got %f", a.DemandBoost)
	}
	if a.DemandProvenance != "ml_unavailable" {
		t.Fatalf("demand_provenance: want ml_unavailable, got %s", a.DemandProvenance)
	}
}

package server_test

// Phase 81: end-to-end rehearsal of a NIGERIAN GA tenant migration —
// the dual-market proof. A Lagos operator's bundle commits through the
// importer and the migrated site must render NGN pricing, Lagos stock
// imagery and the v3 template, with zero EUR leakage.

import (
	"net/http"
	"strings"
	"testing"
)

func TestMigrateGANigeriaRehearsal81(t *testing.T) {
	env := newEnv(t)
	dryFalse := false

	bundle := map[string]any{
		"tenant": map[string]any{
			"slug": "ga-lagos-executive", "name": "Lagos Executive Rides",
			"currency": "NGN", "country": "NG",
			"brand": map[string]any{"whatsapp_number": "+2348012345678"},
		},
		"services": []map[string]any{
			{"name": "MMIA Airport Transfer", "vertical": "CHAUFFEUR_POINT_TO_POINT",
				"base_minor": 4500000, "currency": "NGN", "auto_quotable": true},
			{"name": "Lekki-Ikoyi Hourly", "vertical": "CHAUFFEUR_HOURLY",
				"base_minor": 2500000, "currency": "NGN", "per_hour_minor": 1500000},
		},
		"areas": []map[string]any{
			{"name": "Lagos Island", "polygon": [][]float64{{6.41, 3.38}, {6.47, 3.38}, {6.47, 3.46}, {6.41, 3.46}}},
		},
		"clients": []map[string]any{
			{"full_name": "Adaeze Okafor", "phone": "+2348011112222"},
		},
		"site": map[string]any{
			"locales": []string{"en"},
			"theme":   map[string]any{"preset": "lagos-modern"},
		},
	}

	var rep map[string]any
	env.do("POST", "/v1/platform/migrate/ga", "", map[string]any{
		"dry_run": dryFalse, "bundle": bundle,
	}, http.StatusCreated, &rep)
	if rep["created"].(float64) != 6 { // tenant + 2 services + 1 area + 1 client + site
		t.Fatalf("rehearsal commit: %v", rep)
	}

	// The migrated Lagos site renders: NGN catalog, NG stock, v3 template.
	code, _, body := getHost(t, env.server.URL, "/site/ga-lagos-executive/", "", "", "")
	if code != http.StatusOK {
		t.Fatalf("lagos site: got %d", code)
	}
	for _, want := range []string{
		"MMIA Airport Transfer",
		"design-classic hero-fullbleed motion-",
		"images.unsplash.com", // NG stock hero (photo-1618828665011 pool)
		"Lagos Island",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("lagos site missing %q", want)
		}
	}
	if strings.Contains(body, "EUR") || strings.Contains(body, "€") {
		t.Fatal("EUR leaked into an NGN tenant site — currencies never blend")
	}

	// Booking page carries the NGN offer in JSON-LD.
	var tenants []map[string]any
	env.do("GET", "/v1/platform/tenants", "", nil, http.StatusOK, &tenants)
	var id string
	for _, tn := range tenants {
		if tn["slug"] == "ga-lagos-executive" {
			id = tn["id"].(string)
		}
	}
	var svcs []map[string]any
	env.do("GET", "/v1/catalog", id, nil, http.StatusOK, &svcs)
	if len(svcs) != 2 {
		t.Fatalf("migrated catalog: %v", svcs)
	}
	svcID := svcs[0]["id"].(string)
	code, _, book := getHost(t, env.server.URL, "/site/ga-lagos-executive/book/"+svcID, "", "", "")
	if code != http.StatusOK {
		t.Fatalf("lagos booking page: got %d", code)
	}
	if !strings.Contains(book, `"priceCurrency":"NGN"`) {
		t.Fatal("booking JSON-LD missing NGN offer")
	}
}

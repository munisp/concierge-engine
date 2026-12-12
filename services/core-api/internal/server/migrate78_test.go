package server_test

// Phase 78: GA migration tooling — dry-run posture, idempotent commit,
// per-entity report, currency discipline, site seed validation.

import (
	"net/http"
	"testing"
)

func gaBundle() map[string]any {
	return map[string]any{
		"tenant": map[string]any{
			"slug": "ga-lisboa-prime", "name": "Lisboa Prime Chauffeur",
			"currency": "EUR", "country": "PT",
			"brand": map[string]any{"whatsapp_number": "+351900000001"},
		},
		"services": []map[string]any{
			{"name": "Airport Transfer", "vertical": "CHAUFFEUR_POINT_TO_POINT",
				"base_minor": 6500, "currency": "EUR", "auto_quotable": true},
			{"name": "Full-Day Hire", "vertical": "CHAUFFEUR_HOURLY",
				"base_minor": 42000, "currency": "EUR", "per_hour_minor": 5500},
		},
		"areas": []map[string]any{
			{"name": "Lisbon", "polygon": [][]float64{{38.69, -9.23}, {38.80, -9.23}, {38.80, -9.09}, {38.69, -9.09}}},
		},
		"clients": []map[string]any{
			{"full_name": "Ana Rocha", "phone": "+351911111111"},
			{"full_name": "Hotel Ritz Concierge", "email": "concierge@ritz.example"},
		},
		"site": map[string]any{
			"locales": []string{"pt-PT", "en"},
			"theme":   map[string]any{"preset": "noir-royale"},
		},
	}
}

func TestMigrateGADryRun78(t *testing.T) {
	env := newEnv(t)

	// Default posture (no dry_run field) writes nothing.
	var rep struct {
		DryRun      bool `json:"dry_run"`
		WouldCreate int  `json:"would_create"`
		Created     int  `json:"created"`
		Rejected    int  `json:"rejected"`
	}
	env.do("POST", "/v1/platform/migrate/ga", "", map[string]any{"bundle": gaBundle()}, http.StatusOK, &rep)
	if !rep.DryRun || rep.WouldCreate != 7 || rep.Created != 0 || rep.Rejected != 0 {
		t.Fatalf("dry-run report wrong: %+v", rep)
	}

	// Nothing was actually created.
	var tenants []map[string]any
	env.do("GET", "/v1/platform/tenants", "", nil, http.StatusOK, &tenants)
	for _, tn := range tenants {
		if tn["slug"] == "ga-lisboa-prime" {
			t.Fatal("dry-run created a tenant")
		}
	}
}

func TestMigrateGACommitAndIdempotency78(t *testing.T) {
	env := newEnv(t)
	dryFalse := false
	post := func() map[string]any {
		var rep map[string]any
		env.do("POST", "/v1/platform/migrate/ga", "", map[string]any{
			"dry_run": dryFalse, "bundle": gaBundle(),
		}, http.StatusCreated, &rep)
		return rep
	}

	rep := post()
	// tenant + 2 services + 1 area + 2 clients + site = 7 created.
	if rep["created"].(float64) != 7 {
		t.Fatalf("commit report wrong: %v", rep)
	}

	// Re-run: everything adopted, nothing duplicated, status 200.
	var rep2 map[string]any
	env.do("POST", "/v1/platform/migrate/ga", "", map[string]any{
		"dry_run": dryFalse, "bundle": gaBundle(),
	}, http.StatusOK, &rep2)
	if rep2["created"].(float64) != 0 || rep2["adopted"].(float64) != 7 {
		t.Fatalf("idempotent re-run should adopt all 7: %v", rep2)
	}

	// The migrated tenant renders a live site with the seeded preset.
	var tenants []map[string]any
	env.do("GET", "/v1/platform/tenants", "", nil, http.StatusOK, &tenants)
	var id string
	for _, tn := range tenants {
		if tn["slug"] == "ga-lisboa-prime" {
			id = tn["id"].(string)
		}
	}
	if id == "" {
		t.Fatal("migrated tenant missing")
	}
	code, _, body := getHost(t, env.server.URL, "/site/ga-lisboa-prime/", "", "", "")
	if code != http.StatusOK {
		t.Fatalf("migrated site: got %d", code)
	}
	if !containsStr(body, "Airport Transfer") || !containsStr(body, "design-classic hero-fullbleed") {
		t.Fatal("migrated site missing catalog or v3 template")
	}
}

func TestMigrateGACurrencyDiscipline78(t *testing.T) {
	env := newEnv(t)
	b := gaBundle()
	b["services"] = append(b["services"].([]map[string]any), map[string]any{
		"name": "NGN Airport Run", "vertical": "CHAUFFEUR_POINT_TO_POINT",
		"base_minor": 1500000, "currency": "NGN", // tenant is EUR — must reject, never convert
	})
	var rep struct {
		Rejected int `json:"rejected"`
		Items    []struct {
			Kind, Name, Action, Reason string
		} `json:"items"`
	}
	env.do("POST", "/v1/platform/migrate/ga", "", map[string]any{"bundle": b}, http.StatusOK, &rep)
	if rep.Rejected != 1 {
		t.Fatalf("expected 1 rejected service: %+v", rep)
	}
	found := false
	for _, it := range rep.Items {
		if it.Name == "NGN Airport Run" && it.Action == "rejected" {
			found = true
		}
	}
	if !found {
		t.Fatal("NGN service not reported as rejected")
	}
}

func TestMigrateGAValidation78(t *testing.T) {
	env := newEnv(t)
	// Missing slug/name -> 422; bad currency -> 422.
	env.do("POST", "/v1/platform/migrate/ga", "", map[string]any{
		"bundle": map[string]any{"tenant": map[string]any{"slug": "x"}},
	}, http.StatusUnprocessableEntity, nil)
	bad := gaBundle()
	bad["tenant"].(map[string]any)["currency"] = "USD"
	env.do("POST", "/v1/platform/migrate/ga", "", map[string]any{"bundle": bad},
		http.StatusUnprocessableEntity, nil)
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

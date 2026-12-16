package server_test

import (
	"net/http"
	"testing"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/model"
)

// 2026-12-16: each business has its own time zone, set from its currency at creation, editable in
// Settings, and validated; naira businesses get naira identity-check limits instead of the euro ones.
func TestBusinessTimeZone(t *testing.T) {
	env := newEnv(t) // EUR business

	var tn model.Tenant
	env.do("GET", "/v1/tenant", env.tenantID, nil, http.StatusOK, &tn)
	if tn.TimeZone != "Europe/Lisbon" {
		t.Fatalf("EUR business zone = %q, want Europe/Lisbon", tn.TimeZone)
	}

	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{"time_zone": "Europe/London"}, http.StatusOK, &tn)
	env.do("GET", "/v1/tenant", env.tenantID, nil, http.StatusOK, &tn)
	if tn.TimeZone != "Europe/London" {
		t.Fatalf("zone after PUT = %q", tn.TimeZone)
	}
	// Another config's PUT leaves the zone alone.
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"retention_config": map[string]any{"geo_stamps_days": 30},
	}, http.StatusOK, &tn)
	if tn.TimeZone != "Europe/London" {
		t.Fatalf("zone wiped by another config's save: %q", tn.TimeZone)
	}
	for _, bad := range []string{"Mars/Olympus", "Local", "../../etc/passwd"} {
		env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{"time_zone": bad}, http.StatusUnprocessableEntity, nil)
	}

	var ng model.Tenant
	env.do("POST", "/v1/platform/tenants", "", model.Tenant{
		Slug: "lagos-cars", Name: "Lagos Cars",
		PricingRules: model.PricingRules{Currency: "NGN", DepositPct: 0.3, QuoteTTLSeconds: 3600},
	}, http.StatusCreated, &ng)
	if ng.TimeZone != "Africa/Lagos" {
		t.Fatalf("NGN business zone = %q", ng.TimeZone)
	}
	if ng.KycConfig.StandardAboveMinor != 1_500_000_000 || ng.KycConfig.EnhancedAboveMinor != 15_000_000_000 {
		t.Fatalf("NGN business identity-check limits = %+v, want naira limits", ng.KycConfig)
	}
	// A ₦100,000 ride needs no identity check (with the euro defaults it did).
	if lvl := domain.RequiredKycLevel(ng.KycConfig, 10_000_000); lvl != "" {
		t.Fatalf("NGN 100,000 ride needs %q check", lvl)
	}

	env.do("POST", "/v1/platform/tenants", "", model.Tenant{
		Slug: "bad-zone", Name: "Bad Zone", TimeZone: "Nowhere/Land",
		PricingRules: model.PricingRules{Currency: "EUR"},
	}, http.StatusUnprocessableEntity, nil)
}

func TestTenantZoneFallbacks(t *testing.T) {
	if z := domain.TenantZone(nil, "NGN").String(); z != "Africa/Lagos" {
		t.Fatalf("NGN fallback = %s", z)
	}
	if z := domain.TenantZone(&model.Tenant{TimeZone: "Asia/Dubai"}, "NGN").String(); z != "Asia/Dubai" {
		t.Fatalf("own zone should win, got %s", z)
	}
	if z := domain.TenantZone(&model.Tenant{}, "XXX").String(); z != "UTC" {
		t.Fatalf("unknown currency = %s, want UTC", z)
	}
}

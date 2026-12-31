package tenantctx

// DDPortugal ROLE-08 / ROLE-09 (2026-12-30).

import (
	"net/http/httptest"
	"testing"

	"concierge-engine/services/core-api/internal/rbac"
)

func TestFinanceAndMarketingRoles(t *testing.T) {
	cases := []struct {
		role, method, path string
		want               bool
	}{
		{"finance", "GET", "/v1/bookings", true},
		{"finance", "GET", "/v1/profit/report", true},
		{"finance", "GET", "/v1/bookings/b1/profit", true},
		{"finance", "GET", "/v1/incentives/report", true},
		{"finance", "GET", "/v1/export/bookings", true},
		{"finance", "GET", "/v1/export/all", false},
		{"finance", "PUT", "/v1/profit-settings", false},
		{"finance", "PUT", "/v1/partner-targets", false},
		{"finance", "POST", "/v1/folios/f1/payments", true},
		{"finance", "POST", "/v1/folios/f1/dispute", true},
		{"finance", "POST", "/v1/bookings/b1/money", true},
		{"finance", "POST", "/v1/corporate/invoices/i1/mark-paid", true},
		{"finance", "POST", "/v1/payments/links", true},
		{"finance", "POST", "/v1/incentives/awards", true},
		{"finance", "POST", "/v1/incentives/awards/a1/apply", true},
		{"finance", "PUT", "/v1/incentive-settings", false},
		{"dispatcher", "POST", "/v1/incentives/awards", false},
		{"finance", "POST", "/v1/dispatch/assignments", false},
		{"finance", "POST", "/v1/leads", false},
		{"finance", "POST", "/v1/bookings/b1/cancel", false},
		{"marketing", "GET", "/v1/leads", true},
		{"marketing", "GET", "/v1/profit/report", false},
		{"marketing", "POST", "/v1/leads", true},
		{"marketing", "POST", "/v1/outreach/campaigns", true},
		{"marketing", "POST", "/v1/promos", true},
		{"marketing", "POST", "/v1/studio/apply", true},
		{"marketing", "POST", "/v1/folios/f1/payments", false},
		{"marketing", "POST", "/v1/dispatch/assignments", false},
		{"marketing", "POST", "/v1/bookings/b1/money", false},
		{"marketing", "GET", "/v1/export/bookings", false},
		{"viewer", "POST", "/v1/folios/f1/payments", false},
		{"dispatcher", "GET", "/v1/profit/report", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest(c.method, c.path, nil)
		if got := scopeOK(r, rbac.ScopesForRole(c.role)); got != c.want {
			t.Errorf("%s %s %s: got %v, want %v", c.role, c.method, c.path, got, c.want)
		}
	}
}

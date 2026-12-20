package server_test

// DDPortugal FIN-09: price changes carry a reason (compulsory when the business says so) and are listed.

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestPriceChangeReasons(t *testing.T) {
	env := newEnv(t)
	var svc struct {
		ID string `json:"id"`
	}
	env.do("POST", "/v1/catalog", env.tenantID, map[string]any{"name": "Airport transfer", "vertical": "CHAUFFEUR_POINT_TO_POINT",
		"currency": "EUR", "base_minor": 9000, "auto_quotable": true}, http.StatusCreated, &svc)

	put := func(body string, reason string) int {
		req, _ := http.NewRequest("PUT", env.server.URL+"/v1/catalog/"+svc.ID, strings.NewReader(body))
		req.Header.Set("X-Tenant-ID", env.tenantID)
		req.Header.Set("Content-Type", "application/json")
		if reason != "" {
			req.Header.Set("X-Change-Reason", url.QueryEscape(reason))
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	// Not required yet: a change without a reason goes through and is logged.
	if c := put(`{"base_minor": 9500}`, ""); c != 200 {
		t.Fatalf("no reason, not required: %d", c)
	}
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{"pricing_rules": map[string]any{"currency": "EUR",
		"require_change_reason": true}}, http.StatusOK, nil)
	if c := put(`{"base_minor": 9900}`, ""); c != 422 {
		t.Fatalf("required reason missing: %d", c)
	}
	if c := put(`{"name": "Airport transfer (Lisboa)"}`, ""); c != 200 {
		t.Fatalf("a name change needs no reason: %d", c)
	}
	if c := put(`{"base_minor": 9900}`, "Preço de combustível subiu"); c != 200 {
		t.Fatalf("with reason: %d", c)
	}
	var changes []struct {
		Action string         `json:"action"`
		Detail map[string]any `json:"detail"`
	}
	env.do("GET", "/v1/price-changes", env.tenantID, nil, http.StatusOK, &changes)
	if len(changes) != 3 || changes[0].Action != "price.catalog_price" || changes[0].Detail["reason"] != "Preço de combustível subiu" {
		t.Fatalf("log: %+v", changes)
	}
}

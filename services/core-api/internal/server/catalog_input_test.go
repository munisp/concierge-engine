package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"concierge-engine/services/core-api/internal/model"
)

// rawPost sends body exactly as given and returns the status and error envelope.
func (e *testEnv) rawPost(method, path, tenantID, body, ctype string) (int, map[string]map[string]string) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.server.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("X-Tenant-ID", tenantID)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var env map[string]map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&env)
	return resp.StatusCode, env
}

// A body that cannot be read as the expected JSON is the caller's mistake: 400, with a message they can act on.
func TestUnreadableBodiesAreBadRequests(t *testing.T) {
	env := newEnv(t)
	cases := map[string]struct{ body, ctype, msg string }{
		"malformed":      {`{"name": "x",`, "application/json", "not valid JSON"},
		"empty":          {``, "application/json", "empty"},
		"text for a num": {`{"name":"x","vertical":"chauffeur","currency":"EUR","base_minor":"ninety"}`, "application/json", `"base_minor" must be a int64`},
		"huge number":    {`{"name":"x","vertical":"chauffeur","currency":"EUR","base_minor":99999999999999999999999}`, "application/json", "base_minor"},
		"form body":      {`name=x`, "application/x-www-form-urlencoded", "not valid JSON"},
		"unknown field":  {`{"nme":"x"}`, "application/json", "unknown field"},
	}
	for name, c := range cases {
		code, e := env.rawPost("POST", "/v1/catalog", env.tenantID, c.body, c.ctype)
		if code != http.StatusBadRequest || e["error"]["code"] != "bad_request" || !strings.Contains(e["error"]["message"], c.msg) {
			t.Errorf("%s: got %d %v, want 400 bad_request containing %q", name, code, e, c.msg)
		}
	}
}

// The catalog only takes real prices: a real currency, no negative amounts, a sensible name and type label.
func TestCatalogRefusesBadValues(t *testing.T) {
	env := newEnv(t)
	ok := model.CatalogService{Name: "Airport Transfer", Vertical: "chauffeur", Currency: "EUR", BaseMinor: 9500}
	bad := map[string]func(c *model.CatalogService){
		"negative price":    func(c *model.CatalogService) { c.BaseMinor = -500 },
		"negative per km":   func(c *model.CatalogService) { c.PerKMMinor = -1 },
		"made-up currency":  func(c *model.CatalogService) { c.Currency = "XYZ" },
		"long currency":     func(c *model.CatalogService) { c.Currency = "euros" },
		"long name":         func(c *model.CatalogService) { c.Name = strings.Repeat("x", 121) },
		"blank name":        func(c *model.CatalogService) { c.Name = "   " },
		"odd vertical":      func(c *model.CatalogService) { c.Vertical = "<b>ground</b>" },
		"too long vertical": func(c *model.CatalogService) { c.Vertical = strings.Repeat("v", 41) },
	}
	for name, mutate := range bad {
		c := ok
		mutate(&c)
		env.do("POST", "/v1/catalog", env.tenantID, c, http.StatusUnprocessableEntity, nil)
		_ = name
	}
	// Lower-case currency and padded name are cleaned, not refused.
	c := ok
	c.Currency, c.Name, c.Vertical = "eur", "  Airport Transfer  ", "CHAUFFEUR_POINT_TO_POINT"
	var got model.CatalogService
	env.do("POST", "/v1/catalog", env.tenantID, c, http.StatusCreated, &got)
	if got.Currency != "EUR" || got.Name != "Airport Transfer" {
		t.Fatalf("cleaned values: %+v", got)
	}
	// Updates obey the same rules.
	env.do("PUT", "/v1/catalog/"+got.ID, env.tenantID, map[string]any{"currency": "XYZ"}, http.StatusUnprocessableEntity, nil)
	env.do("PUT", "/v1/catalog/"+got.ID, env.tenantID, map[string]any{"name": strings.Repeat("x", 500)}, http.StatusUnprocessableEntity, nil)
	env.do("PUT", "/v1/catalog/"+got.ID, env.tenantID, map[string]any{"currency": " eur "}, http.StatusOK, &got)
	if got.Currency != "EUR" {
		t.Fatalf("update currency not cleaned: %q", got.Currency)
	}
	// A service must be priced in the business's own currency: quotes are worked out in it from the service's
	// amounts, so naira amounts on a euro business would be quoted as euros.
	env.do("PUT", "/v1/catalog/"+got.ID, env.tenantID, map[string]any{"currency": "ngn"}, http.StatusUnprocessableEntity, nil)
	other := ok
	other.Currency = "NGN"
	env.do("POST", "/v1/catalog", env.tenantID, other, http.StatusUnprocessableEntity, nil)
	// No currency given: the business's.
	none := ok
	none.Currency, none.Name = "", "Airport Transfer (no currency)"
	var gotNone model.CatalogService
	env.do("POST", "/v1/catalog", env.tenantID, none, http.StatusCreated, &gotNone)
	if gotNone.Currency != "EUR" {
		t.Fatalf("empty currency not filled with the business's: %q", gotNone.Currency)
	}
	// Corporate accounts take the business's currency when none is given.
	var acct model.CorporateAccount
	env.do("POST", "/v1/corporate/accounts", env.tenantID, map[string]any{"name": "Currency Test Corp"}, http.StatusCreated, &acct)
	if acct.Currency != "EUR" {
		t.Fatalf("corporate account currency: %q", acct.Currency)
	}
}

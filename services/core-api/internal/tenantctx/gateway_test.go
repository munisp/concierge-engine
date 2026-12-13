package tenantctx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/rbac"
)

// Requests through the public gateway (CE_GATEWAY_HEADER) must authenticate;
// the business comes from the token or API key, never from X-Tenant-ID,
// except for the platform-admin role. In-cluster callers are unchanged.
func TestGatewayRequestsMustAuthenticate(t *testing.T) {
	issuer, audience, v, shutdown := setupOIDC(t)
	defer shutdown()
	SetOIDCVerifier(v)
	defer SetOIDCVerifier(nil)
	SetGatewayHeader("X-CE-Gateway")
	defer SetGatewayHeader("")
	SetKeyAuthenticator(func(_ context.Context, header string) (string, []string, string, error) {
		if header == "Bearer cek_writer" {
			return "t-key", []string{"write"}, "", nil
		}
		return "", nil, "", errors.New("nope")
	})
	defer SetKeyAuthenticator(nil)

	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(FromContext(r.Context()) + ":" + rbac.RoleFromContext(r.Context())))
	}))
	exp := time.Now().Add(time.Hour)
	owner := mintJWT(t, issuer, audience, "u1", "org-a", "A", "tenant-owner", exp)
	dispatcher := mintJWT(t, issuer, audience, "u2", "org-a", "A", "dispatcher", exp)
	admin := mintJWT(t, issuer, audience, "u3", "", "", rbac.PlatformAdmin, exp)
	noOrg := mintJWT(t, issuer, audience, "u4", "", "", "viewer", exp)

	do := func(method, path string, gateway bool, auth, tenant string) (int, string) {
		req := httptest.NewRequest(method, path, nil)
		if gateway {
			req.Header.Set("X-CE-Gateway", "1")
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		if tenant != "" {
			req.Header.Set("X-Tenant-ID", tenant)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	cases := []struct {
		name         string
		method, path string
		gateway      bool
		auth, tenant string
		code         int
		body         string
	}{
		{"gateway: header alone is refused", "GET", "/v1/catalog", true, "", "org-a", 401, ""},
		{"in-cluster: header alone still works", "GET", "/v1/catalog", false, "", "org-a", 200, "org-a:"},
		{"business user: business comes from the token", "GET", "/v1/catalog", true, "Bearer " + owner, "org-b", 200, "org-a:tenant-owner"},
		{"token without a business is refused", "GET", "/v1/catalog", true, "Bearer " + noOrg, "org-a", 403, ""},
		{"platform admin chooses the business", "POST", "/v1/catalog", true, "Bearer " + admin, "org-b", 200, "org-b:platform-admin"},
		{"platform admin must choose one", "GET", "/v1/catalog", true, "Bearer " + admin, "", 403, ""},
		{"api key: header cannot override the key's business", "POST", "/v1/catalog", true, "Bearer cek_writer", "org-b", 200, "t-key:"},
		{"platform routes: no token", "GET", "/v1/platform/tenants", true, "", "", 401, ""},
		{"platform routes: business user", "GET", "/v1/platform/tenants", true, "Bearer " + dispatcher, "", 403, ""},
		{"platform routes: platform admin", "GET", "/v1/platform/tenants", true, "Bearer " + admin, "", 200, ":platform-admin"},
		{"platform routes: api key is not enough", "GET", "/v1/platform/tenants", true, "Bearer cek_writer", "", 401, ""},
		{"platform routes: in-cluster unchanged", "GET", "/v1/platform/tenants", false, "", "", 200, ":"},
		{"token links stay public", "GET", "/v1/track/abc", true, "", "", 200, ":"},
	}
	for _, c := range cases {
		code, body := do(c.method, c.path, c.gateway, c.auth, c.tenant)
		if code != c.code || (c.body != "" && body != c.body) {
			t.Errorf("%s: got %d %q, want %d %q", c.name, code, body, c.code, c.body)
		}
	}
}

func TestPlatformRoutesClosedWithoutKeycloak(t *testing.T) {
	SetOIDCVerifier(nil)
	SetGatewayHeader("X-CE-Gateway")
	defer SetGatewayHeader("")
	h := Middleware(http.HandlerFunc(okHandler))
	req := httptest.NewRequest("GET", "/v1/platform/tenants", nil)
	req.Header.Set("X-CE-Gateway", "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("gateway platform request without Keycloak: got %d, want 401", rec.Code)
	}
}

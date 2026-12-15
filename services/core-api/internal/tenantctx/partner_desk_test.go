package tenantctx

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/rbac"
)

func mintPartnerJWT(t *testing.T, iss, aud, orgID, partnerID string) string {
	t.Helper()
	header := base64urlEncodeJSON(map[string]string{"alg": "RS256", "kid": "key-1", "typ": "JWT"})
	claims := map[string]any{
		"iss": iss, "aud": aud, "sub": "desk-1", "exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Add(-time.Minute).Unix(), "org_id": orgID, "org_name": "Tejo Luxe",
		"realm_access": map[string]any{"roles": []string{"default-roles-concierge", "partner"}},
	}
	if partnerID != "" {
		claims["partner_id"] = partnerID
	}
	in := header + "." + base64urlEncodeJSON(claims)
	hash := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, testKey, crypto.SHA256, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	return in + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// A partner-desk sign-in reaches /v1/partner/* only, for the business and
// partner named in its token; without a partner_id it reaches nothing.
func TestMiddlewareOIDCPartnerDesk(t *testing.T) {
	issuer, audience, v, shutdown := setupOIDC(t)
	defer shutdown()
	SetOIDCVerifier(v)
	defer SetOIDCVerifier(nil)

	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(FromContext(r.Context()) + ":" + PartnerFromContext(r.Context()) + ":" + rbac.RoleFromContext(r.Context())))
	}))
	call := func(method, path, token, tenantHeader string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if tenantHeader != "" {
			req.Header.Set("X-Tenant-ID", tenantHeader)
		}
		h.ServeHTTP(rec, req)
		return rec
	}

	token := mintPartnerJWT(t, issuer, audience, "org-7", "ptn-3")
	if rec := call(http.MethodPost, "/v1/partner/bookings", token, ""); rec.Code != http.StatusOK || rec.Body.String() != "org-7:ptn-3:partner" {
		t.Fatalf("partner desk: %d %q", rec.Code, rec.Body.String())
	}
	// The business comes from the token, never a header.
	if rec := call(http.MethodGet, "/v1/partner/me", token, "org-other"); rec.Body.String() != "org-7:ptn-3:partner" {
		t.Fatalf("tenant header must be ignored: %q", rec.Body.String())
	}
	for _, path := range []string{"/v1/requests", "/v1/clients/resolve", "/v1/partners", "/v1/catalog"} {
		if rec := call(http.MethodGet, path, token, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("partner token on %s: %d", path, rec.Code)
		}
	}
	noPartner := mintPartnerJWT(t, issuer, audience, "org-7", "")
	if rec := call(http.MethodGet, "/v1/partner/me", noPartner, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("partner role without partner_id: %d", rec.Code)
	}
}

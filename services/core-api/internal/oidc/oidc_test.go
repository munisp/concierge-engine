package oidc

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestVerifierInactive(t *testing.T) {
	v := NewVerifier(Config{})
	if v.IsConfigured() {
		t.Fatal("empty config should be inactive")
	}
	claims, err := v.Authenticate(t.Context(), "Bearer anything")
	if err != nil {
		t.Fatalf("inactive verifier must not error: %v", err)
	}
	if claims != nil {
		t.Fatal("inactive verifier must return nil claims")
	}
}

func TestValidToken(t *testing.T) {
	issuer, audience, shutdown := newFakeKeycloak(t)
	defer shutdown()

	v := NewVerifier(Config{IssuerURL: issuer, Audience: audience})
	if err := v.RefreshJWKS(t.Context()); err != nil {
		t.Fatalf("jwks refresh: %v", err)
	}

	token := mintJWT(t, issuer, audience, "sub-1", "org-42", "Acme", "dispatcher", time.Now().Add(time.Hour))
	claims, err := v.Authenticate(t.Context(), "Bearer "+token)
	if err != nil {
		t.Fatalf("valid token rejected: %v", err)
	}
	if claims == nil {
		t.Fatal("expected claims, got nil")
	}
	if claims.Subject != "sub-1" {
		t.Fatalf("subject: got %q want sub-1", claims.Subject)
	}
	if claims.TenantID != "org-42" {
		t.Fatalf("tenant: got %q want org-42", claims.TenantID)
	}
	if claims.OrgName != "Acme" {
		t.Fatalf("org_name: got %q want Acme", claims.OrgName)
	}
	if claims.PrimaryRole() != "dispatcher" {
		t.Fatalf("role: got %q want dispatcher", claims.PrimaryRole())
	}
}

func TestExpiredToken(t *testing.T) {
	issuer, audience, shutdown := newFakeKeycloak(t)
	defer shutdown()

	v := NewVerifier(Config{IssuerURL: issuer, Audience: audience})
	if err := v.RefreshJWKS(t.Context()); err != nil {
		t.Fatalf("jwks refresh: %v", err)
	}

	token := mintJWT(t, issuer, audience, "sub-1", "org-42", "Acme", "dispatcher", time.Now().Add(-time.Hour))
	_, err := v.Authenticate(t.Context(), "Bearer "+token)
	if err != ErrExpired {
		t.Fatalf("expired token must return ErrExpired, got %v", err)
	}
}

func TestWrongAudience(t *testing.T) {
	issuer, _, shutdown := newFakeKeycloak(t)
	defer shutdown()

	v := NewVerifier(Config{IssuerURL: issuer, Audience: "wrong-aud"})
	if err := v.RefreshJWKS(t.Context()); err != nil {
		t.Fatalf("jwks refresh: %v", err)
	}

	token := mintJWT(t, issuer, "core-api", "sub-1", "org-42", "Acme", "dispatcher", time.Now().Add(time.Hour))
	_, err := v.Authenticate(t.Context(), "Bearer "+token)
	if err != ErrInvalidToken {
		t.Fatalf("wrong audience must return ErrInvalidToken, got %v", err)
	}
}

func TestWrongIssuer(t *testing.T) {
	issuer, audience, shutdown := newFakeKeycloak(t)
	defer shutdown()

	v := NewVerifier(Config{IssuerURL: issuer, Audience: audience})
	if err := v.RefreshJWKS(t.Context()); err != nil {
		t.Fatalf("jwks refresh: %v", err)
	}

	token := mintJWT(t, "https://evil.com/realms/other", audience, "sub-1", "org-42", "Acme", "dispatcher", time.Now().Add(time.Hour))
	_, err := v.Authenticate(t.Context(), "Bearer "+token)
	if err != ErrInvalidToken {
		t.Fatalf("wrong issuer must return ErrInvalidToken, got %v", err)
	}
}

func TestTamperedSignature(t *testing.T) {
	issuer, audience, shutdown := newFakeKeycloak(t)
	defer shutdown()

	v := NewVerifier(Config{IssuerURL: issuer, Audience: audience})
	if err := v.RefreshJWKS(t.Context()); err != nil {
		t.Fatalf("jwks refresh: %v", err)
	}

	token := mintJWT(t, issuer, audience, "sub-1", "org-42", "Acme", "dispatcher", time.Now().Add(time.Hour))
	// Tamper the payload (change tenant) while keeping the original signature.
	parts := strings.Split(token, ".")
	tamperedPayload := base64urlEncodeJSON(map[string]any{
		"iss": issuer, "aud": audience, "sub": "sub-1",
		"exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Add(-time.Minute).Unix(),
		"org_id": "tampered", "org_name": "Acme", "role": "dispatcher",
	})
	tampered := parts[0] + "." + tamperedPayload + "." + parts[2]
	_, err := v.Authenticate(t.Context(), "Bearer "+tampered)
	if err != ErrInvalidToken {
		t.Fatalf("tampered signature must return ErrInvalidToken, got %v", err)
	}
}

func TestApiKeyFallback(t *testing.T) {
	issuer, audience, shutdown := newFakeKeycloak(t)
	defer shutdown()

	v := NewVerifier(Config{IssuerURL: issuer, Audience: audience})
	if err := v.RefreshJWKS(t.Context()); err != nil {
		t.Fatalf("jwks refresh: %v", err)
	}

	// API keys (cek_...) are not JWTs and must fall through (nil, nil)
	claims, err := v.Authenticate(t.Context(), "Bearer cek_abc123")
	if err != nil {
		t.Fatalf("api key must not error: %v", err)
	}
	if claims != nil {
		t.Fatal("api key must fall through with nil claims")
	}
}

func TestRealmAccessRoles(t *testing.T) {
	issuer, audience, shutdown := newFakeKeycloak(t)
	defer shutdown()

	v := NewVerifier(Config{IssuerURL: issuer, Audience: audience})
	if err := v.RefreshJWKS(t.Context()); err != nil {
		t.Fatalf("jwks refresh: %v", err)
	}

	// Token with realm_access.roles (Keycloak default) but no "role" claim
	token := mintJWTWithRealmAccess(t, issuer, audience, "sub-1", "org-42", "Acme", []string{"viewer", "concierge"}, time.Now().Add(time.Hour))
	claims, err := v.Authenticate(t.Context(), "Bearer "+token)
	if err != nil {
		t.Fatalf("valid token rejected: %v", err)
	}
	if len(claims.Roles) != 2 || claims.Roles[0] != "viewer" || claims.Roles[1] != "concierge" {
		t.Fatalf("roles: got %v", claims.Roles)
	}
}

func TestJWKSBackgroundRefresh(t *testing.T) {
	issuer, audience, shutdown := newFakeKeycloak(t)
	defer shutdown()

	v := NewVerifier(Config{IssuerURL: issuer, Audience: audience, CacheTTL: 100 * time.Millisecond, RefreshBefore: 10 * time.Millisecond})
	cancel := v.StartBackgroundRefresh(t.Context())
	defer cancel()

	// Wait for background refresh
	time.Sleep(200 * time.Millisecond)

	token := mintJWT(t, issuer, audience, "sub-1", "org-42", "Acme", "dispatcher", time.Now().Add(time.Hour))
	claims, err := v.Authenticate(t.Context(), "Bearer "+token)
	if err != nil {
		t.Fatalf("token rejected after background refresh: %v", err)
	}
	if claims == nil {
		t.Fatal("expected claims after refresh")
	}
}

// ------------------------------------------------------------------ helpers

var testKey *rsa.PrivateKey

func init() {
	var err error
	testKey, err = rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
}

func newFakeKeycloak(t *testing.T) (issuer string, audience string, shutdown func()) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/protocol/openid-connect/certs", func(w http.ResponseWriter, r *http.Request) {
		n := base64urlEncode(testKey.PublicKey.N.Bytes())
		e := base64urlEncode(bigIntToBytes(testKey.PublicKey.E))
		jwks := map[string]any{
			"keys": []map[string]any{
				{"kty": "RSA", "kid": "key-1", "use": "sig", "alg": "RS256", "n": n, "e": e},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(jwks)
	})
	srv := httptest.NewServer(mux)
	return srv.URL, "core-api", srv.Close
}

func mintJWT(t *testing.T, iss, aud, sub, orgID, orgName, role string, exp time.Time) string {
	t.Helper()
	header := base64urlEncodeJSON(map[string]string{"alg": "RS256", "kid": "key-1", "typ": "JWT"})
	payload := base64urlEncodeJSON(map[string]any{
		"iss":      iss,
		"aud":      aud,
		"sub":      sub,
		"exp":      exp.Unix(),
		"iat":      time.Now().Add(-time.Minute).Unix(),
		"org_id":   orgID,
		"org_name": orgName,
		"role":     role,
		"email":    sub + "@example.com",
	})
	signingInput := header + "." + payload
	hash := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, testKey, crypto.SHA256, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	return signingInput + "." + base64urlEncode(sig)
}

func mintJWTWithRealmAccess(t *testing.T, iss, aud, sub, orgID, orgName string, roles []string, exp time.Time) string {
	t.Helper()
	header := base64urlEncodeJSON(map[string]string{"alg": "RS256", "kid": "key-1", "typ": "JWT"})
	payload := base64urlEncodeJSON(map[string]any{
		"iss":      iss,
		"aud":      aud,
		"sub":      sub,
		"exp":      exp.Unix(),
		"iat":      time.Now().Add(-time.Minute).Unix(),
		"org_id":   orgID,
		"org_name": orgName,
		"realm_access": map[string]any{"roles": roles},
		"email":      sub + "@example.com",
	})
	signingInput := header + "." + payload
	hash := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, testKey, crypto.SHA256, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	return signingInput + "." + base64urlEncode(sig)
}

func base64urlEncode(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

func base64urlEncodeJSON(v any) string {
	b, _ := json.Marshal(v)
	return base64urlEncode(b)
}

func bigIntToBytes(n int) []byte {
	if n == 0 {
		return []byte{0}
	}
	var buf []byte
	for n > 0 {
		buf = append([]byte{byte(n & 0xff)}, buf...)
		n >>= 8
	}
	return buf
}

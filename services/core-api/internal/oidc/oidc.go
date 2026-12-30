// Package oidc implements OIDC bearer-token authentication for Keycloak.
// It verifies RS256 JWTs against a JWKS endpoint with caching and background
// refresh. When the Keycloak issuer is not configured the middleware is
// inactive and returns nil, leaving the caller to fall through to API-key
// auth (fail-closed, honest, logged).
package oidc

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidToken = errors.New("invalid token")
	ErrExpired      = errors.New("token expired")
	ErrJWKSFetch    = errors.New("jwks fetch failed")
)

// Config holds the runtime Keycloak settings.
type Config struct {
	IssuerURL     string        // e.g. https://keycloak.example.com/realms/concierge
	Audience      string        // e.g. core-api
	JWKSURL       string        // derived: IssuerURL + "/protocol/openid-connect/certs"
	CacheTTL      time.Duration // default 15m
	RefreshBefore time.Duration // refresh JWKS this long before expiry (default 2m)
	HTTPClient    *http.Client
}

func (c *Config) withDefaults() Config {
	out := *c
	if out.JWKSURL == "" && out.IssuerURL != "" {
		out.JWKSURL = strings.TrimSuffix(out.IssuerURL, "/") + "/protocol/openid-connect/certs"
	}
	if out.CacheTTL <= 0 {
		out.CacheTTL = 15 * time.Minute
	}
	if out.RefreshBefore <= 0 {
		out.RefreshBefore = 2 * time.Minute
	}
	if out.HTTPClient == nil {
		out.HTTPClient = http.DefaultClient
	}
	return out
}

// Verifier performs JWT signature and claim validation.
type Verifier struct {
	cfg   Config
	mu    sync.RWMutex
	cache *jwksCache
}

type jwksCache struct {
	keys      map[string]*rsa.PublicKey
	expiresAt time.Time
}

// NewVerifier creates a verifier. If cfg.IssuerURL is empty the verifier is
// inactive: Authenticate always returns (nil, nil) so callers fall through.
func NewVerifier(cfg Config) *Verifier {
	cfg = cfg.withDefaults()
	return &Verifier{cfg: cfg}
}

// Claims holds the extracted and validated token claims.
type Claims struct {
	Subject  string
	TenantID string // from org_id claim
	OrgName  string // from org_name claim
	Roles    []string
	Email    string
	// PartnerID (partner_id claim): set only for partner-desk users — a hotel
	// or referral partner's staff. Their token reaches /v1/partner/* only.
	PartnerID string
}

// PrimaryRole returns the first role, or "" if none.
func (c *Claims) PrimaryRole() string {
	if len(c.Roles) > 0 {
		return c.Roles[0]
	}
	return ""
}

// IssuerURL exposes the configured issuer for logging.
func (v *Verifier) IssuerURL() string {
	return v.cfg.IssuerURL
}

// Authenticate verifies a Bearer token. Returns (claims, nil) on success,
// (nil, nil) when the verifier is inactive (issuer not configured) or the
// header is not a JWT shape, and (nil, error) on verification failure.
func (v *Verifier) Authenticate(ctx context.Context, authHeader string) (*Claims, error) {
	if v.cfg.IssuerURL == "" {
		return nil, nil // inactive — fall through to API-key auth
	}
	const prefix = "Bearer "
	if !strings.HasPrefix(authHeader, prefix) {
		return nil, nil // not a bearer token — fall through
	}
	token := strings.TrimPrefix(authHeader, prefix)
	// Quick heuristic: JWTs have three base64url segments separated by dots.
	// API keys (cek_...) do not.
	if !looksLikeJWT(token) {
		return nil, nil // fall through to API-key auth
	}
	return v.verify(ctx, token)
}

func looksLikeJWT(token string) bool {
	parts := strings.Split(token, ".")
	return len(parts) == 3 && len(parts[0]) > 0 && len(parts[1]) > 0 && len(parts[2]) > 0
}

func (v *Verifier) verify(ctx context.Context, token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrInvalidToken
	}

	// Decode header
	hdrJSON, err := base64urlDecode(parts[0])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(hdrJSON, &header); err != nil {
		return nil, ErrInvalidToken
	}
	if subtle.ConstantTimeCompare([]byte(header.Alg), []byte("RS256")) != 1 {
		return nil, ErrInvalidToken
	}

	// Decode payload
	payJSON, err := base64urlDecode(parts[1])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var payload struct {
		Iss         string  `json:"iss"`
		Aud         any     `json:"aud"`
		Exp         float64 `json:"exp"`
		Iat         float64 `json:"iat"`
		Sub         string  `json:"sub"`
		Email       string  `json:"email"`
		OrgID       string  `json:"org_id"`
		OrgName     string  `json:"org_name"`
		PartnerID   string  `json:"partner_id"`
		RealmAccess struct {
			Roles []string `json:"roles"`
		} `json:"realm_access"` // Keycloak wraps roles
		Role string `json:"role"` // liveryos pair pattern: single role claim
	}
	if err := json.Unmarshal(payJSON, &payload); err != nil {
		return nil, ErrInvalidToken
	}

	// Validate issuer (constant-time prefix only; full equality is fine here)
	if payload.Iss == "" || payload.Iss != v.cfg.IssuerURL {
		return nil, ErrInvalidToken
	}

	// Validate audience
	if !audienceContains(payload.Aud, v.cfg.Audience) {
		return nil, ErrInvalidToken
	}

	// Validate expiry
	now := time.Now().Unix()
	if payload.Exp == 0 || int64(payload.Exp) < now {
		return nil, ErrExpired
	}

	// Fetch JWKS and verify signature
	pub, err := v.getKey(ctx, header.Kid)
	if err != nil {
		return nil, err
	}

	signingInput := parts[0] + "." + parts[1]
	sig, err := base64urlDecode(parts[2])
	if err != nil {
		return nil, ErrInvalidToken
	}

	hash := sha256.Sum256([]byte(signingInput))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, hash[:], sig); err != nil {
		return nil, ErrInvalidToken
	}

	// Extract roles: prefer "role" claim (liveryos pair pattern), fall back to realm_access.roles
	roles := extractRoles(payload.Role, payload.RealmAccess.Roles)

	return &Claims{
		Subject:   payload.Sub,
		TenantID:  payload.OrgID,
		OrgName:   payload.OrgName,
		Roles:     roles,
		Email:     payload.Email,
		PartnerID: payload.PartnerID,
	}, nil
}

// appRoles are the roles the API understands. Keycloak also puts its own
// entries (default-roles-<realm>, offline_access, uma_authorization) in
// realm_access.roles; those carry no permissions and are dropped, so the
// first role is always an application role. Give each user one of these.
var appRoles = map[string]bool{
	"platform-admin": true, "tenant-owner": true, "concierge": true,
	"dispatcher": true, "chauffeur": true, "viewer": true, "partner": true,
	"finance": true, "marketing": true,
}

func extractRoles(role string, realmRoles []string) []string {
	if role != "" {
		return []string{role}
	}
	var out []string
	for _, r := range realmRoles {
		if appRoles[r] {
			out = append(out, r)
		}
	}
	return out
}

func audienceContains(aud any, want string) bool {
	switch v := aud.(type) {
	case string:
		return v == want
	case []any:
		for _, a := range v {
			if s, ok := a.(string); ok && s == want {
				return true
			}
		}
	}
	return false
}

func base64urlDecode(s string) ([]byte, error) {
	// Add padding if needed
	if m := len(s) % 4; m != 0 {
		s += strings.Repeat("=", 4-m)
	}
	return base64.URLEncoding.DecodeString(s)
}

func (v *Verifier) getKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.RLock()
	c := v.cache
	v.mu.RUnlock()

	if c != nil && time.Now().Before(c.expiresAt) {
		if pub, ok := c.keys[kid]; ok {
			return pub, nil
		}
		// Key not in cache; we might have a stale JWKS. Trigger refresh below.
	}

	// Need fresh JWKS
	v.mu.Lock()
	defer v.mu.Unlock()

	// Double-check after acquiring write lock
	if v.cache != nil && time.Now().Before(v.cache.expiresAt) {
		if pub, ok := v.cache.keys[kid]; ok {
			return pub, nil
		}
	}

	keys, err := v.fetchJWKS(ctx)
	if err != nil {
		return nil, err
	}
	v.cache = &jwksCache{
		keys:      keys,
		expiresAt: time.Now().Add(v.cfg.CacheTTL),
	}
	if pub, ok := keys[kid]; ok {
		return pub, nil
	}
	return nil, ErrInvalidToken
}

func (v *Verifier) fetchJWKS(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.cfg.JWKSURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrJWKSFetch, err)
	}
	resp, err := v.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrJWKSFetch, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", ErrJWKSFetch, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrJWKSFetch, err)
	}

	var jwks struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
			Alg string `json:"alg"`
			Use string `json:"use"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(body, &jwks); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrJWKSFetch, err)
	}

	keys := make(map[string]*rsa.PublicKey, len(jwks.Keys))
	for _, k := range jwks.Keys {
		if k.Kty != "RSA" {
			continue
		}
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		nBytes, err := base64urlDecode(k.N)
		if err != nil {
			continue
		}
		eBytes, err := base64urlDecode(k.E)
		if err != nil {
			continue
		}
		n := new(big.Int).SetBytes(nBytes)
		e := int(new(big.Int).SetBytes(eBytes).Int64())
		if e == 0 {
			e = 65537 // default RSA exponent
		}
		keys[k.Kid] = &rsa.PublicKey{N: n, E: e}
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: no valid RSA keys", ErrJWKSFetch)
	}
	return keys, nil
}

// RefreshJWKS forces an immediate JWKS refresh. Useful for tests and for
// background refresh goroutines.
func (v *Verifier) RefreshJWKS(ctx context.Context) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	keys, err := v.fetchJWKS(ctx)
	if err != nil {
		return err
	}
	v.cache = &jwksCache{
		keys:      keys,
		expiresAt: time.Now().Add(v.cfg.CacheTTL),
	}
	return nil
}

// StartBackgroundRefresh begins a goroutine that refreshes the JWKS before
// the cache expires. Call the returned cancel func to stop it.
func (v *Verifier) StartBackgroundRefresh(ctx context.Context) func() {
	if v.cfg.IssuerURL == "" {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		ticker := time.NewTicker(v.cfg.CacheTTL - v.cfg.RefreshBefore)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = v.RefreshJWKS(ctx)
			}
		}
	}()
	return cancel
}

// IsConfigured reports whether the verifier has a Keycloak issuer configured.
func (v *Verifier) IsConfigured() bool {
	return v.cfg.IssuerURL != ""
}

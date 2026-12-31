// Package tenantctx resolves the tenant for every request (Master Spec §13:
// every service tenant-scoped by enforced data filters; RLS verified in tests).
// In production APISIX validates the OIDC JWT and injects X-Tenant-ID; in dev
// the header is trusted directly. Phase 3 adds the public-API path: a
// "Bearer cek_..." API key resolves tenant + scopes server-side.
//
// Keycloak OIDC integration: when CE_KEYCLOAK_ISSUER is configured, JWT
// bearer tokens are verified first (RS256, JWKS, issuer/audience/exp).
// Valid tokens populate tenant (org_id claim) and scopes (role claim).
// Invalid/expired tokens return 401 and never fall through to anonymous.
// When Keycloak is not configured the OIDC path is inactive and the
// existing API-key path governs (honest, logged).
package tenantctx

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/oidc"
	"concierge-engine/services/core-api/internal/rbac"
)

type ctxKey struct{}
type ctxScopesKey struct{}
type ctxPartnerKey struct{}

func FromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxKey{}).(string)
	return v
}

type ctxActorKey struct{}

// WithActor / Actor (DDPortugal FIN-09): who is acting — the signed-in user's e-mail (else their id), or
// "api-key". Recorded on price changes.
func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, ctxActorKey{}, actor)
}

func Actor(ctx context.Context) string {
	if v, _ := ctx.Value(ctxActorKey{}).(string); v != "" {
		return v
	}
	return "system"
}

func WithTenant(ctx context.Context, tenantID string) context.Context {
	return context.WithValue(ctx, ctxKey{}, tenantID)
}

// ScopesFromContext returns the API-key scopes, nil when the request was
// tenant-header authed (internal/OIDC path — full access).
func ScopesFromContext(ctx context.Context) []string {
	v, _ := ctx.Value(ctxScopesKey{}).([]string)
	return v
}

// PartnerFromContext returns the partner a partner-scoped API key is bound
// to (Phase 56), "" for tenant-header and tenant-wide key requests.
func PartnerFromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxPartnerKey{}).(string)
	return v
}

// KeyAuthenticator resolves a "Bearer cek_..." header to
// (tenantID, scopes, partnerID). partnerID is non-empty only for
// partner-scoped keys (Phase 56). Set once at startup by the server
// package (avoids an import cycle).
type KeyAuthenticator func(ctx context.Context, authHeader string) (tenantID string, scopes []string, partnerID string, err error)

var keyAuth KeyAuthenticator
var oidcVerifier *oidc.Verifier

func SetKeyAuthenticator(a KeyAuthenticator) { keyAuth = a }

// gatewayHeader: see config.GatewayHeader. Requests that carry it came in
// through the public gateway and must authenticate.
var gatewayHeader string

// SetGatewayHeader sets the header the public gateway stamps on every
// request it forwards ("" = off). Called once at startup.
func SetGatewayHeader(h string) {
	gatewayHeader = h
	if h != "" {
		log.Println("auth: requests via the gateway (" + h + ") must carry a Keycloak token or API key")
	}
}

func viaGateway(r *http.Request) bool {
	return gatewayHeader != "" && r.Header.Get(gatewayHeader) != ""
}

func writeUnauthorized(w http.ResponseWriter, code, msg string) {
	httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{
		"error": map[string]string{"code": code, "message": msg},
	})
}

// platformAdmin authorizes a gateway request to /v1/platform/*: only a valid
// Keycloak token with the platform-admin role gets through.
func platformAdmin(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	if oidcVerifier == nil || !oidcVerifier.IsConfigured() {
		writeUnauthorized(w, "unauthorized", "sign-in required")
		return r, false
	}
	claims, err := oidcVerifier.Authenticate(r.Context(), r.Header.Get("Authorization"))
	if err == oidc.ErrExpired {
		writeUnauthorized(w, "token_expired", "token expired")
		return r, false
	}
	if err != nil || claims == nil {
		writeUnauthorized(w, "unauthorized", "sign-in required")
		return r, false
	}
	if claims.PrimaryRole() != rbac.PlatformAdmin {
		httpx.WriteError(w, httpx.ErrForbidden)
		return r, false
	}
	return r.WithContext(rbac.WithRole(r.Context(), rbac.PlatformAdmin)), true
}

// SetOIDCVerifier wires the OIDC verifier into the middleware.
// Called once at startup by the server package.
func SetOIDCVerifier(v *oidc.Verifier) {
	oidcVerifier = v
	if v != nil && v.IsConfigured() {
		log.Println("auth: Keycloak OIDC verifier active (issuer " + v.IssuerURL() + ")")
	} else {
		log.Println("auth: Keycloak OIDC not configured — API-key path governs")
	}
}

// tenantScoped reports whether the path requires a resolved tenant.
// /v1/trips/, /v1/track/, /v1/portal/, /v1/unsub/, /v1/reopt/,
// /v1/consent/, /v1/statement/ and /v1/pay/ are token-authenticated (the
// HMAC link IS the credential —
// chauffeur, passenger, partner and email recipient never carry a tenant
// header).
func tenantScoped(path string) bool {
	return strings.HasPrefix(path, "/v1/") &&
		!strings.HasPrefix(path, "/v1/platform/") &&
		!strings.HasPrefix(path, "/v1/trips/") &&
		!strings.HasPrefix(path, "/v1/track/") &&
		!strings.HasPrefix(path, "/v1/portal/") &&
		!strings.HasPrefix(path, "/v1/unsub/") &&
		!strings.HasPrefix(path, "/v1/reopt/") &&
		!strings.HasPrefix(path, "/v1/consent/") &&
		!strings.HasPrefix(path, "/v1/statement/") &&
		!strings.HasPrefix(path, "/v1/pay/") &&
		path != "/v1/register" && path != "/v1/register/confirm" && // Register your business: public, no business yet
		!strings.HasPrefix(path, "/v1/hooks/meta/") && // signed with the Meta app secret; tenant in the path
		path != "/v1/payments/stripe/webhook" &&
		path != "/v1/payments/paystack/webhook"
}

// scopeOK enforces API-key scopes: reads need "read" ("write" implies it),
// mutations need "write", webhook administration needs "webhooks:manage".
func scopeOK(r *http.Request, scopes []string) bool {
	has := scopeListHas
	if strings.HasPrefix(r.URL.Path, "/v1/webhooks") && r.Method != http.MethodGet {
		return has(scopes, "webhooks:manage")
	}
	// Owner-level actions (audit BUG-03, BUG-05): a client's full personal-data
	// export and the AI autonomy dial. "webhooks:manage" is the owner scope
	// (tenant-owner, platform-admin, or an owner-issued key).
	if ownerOnly(r) {
		if has(scopes, "webhooks:manage") {
			return true
		}
		// DDPortugal ROLE-08: finance reads these and records incentive awards (in its write list), but the
		// owner-only check runs first, so the award write is allowed here too.
		return has(scopes, "finance") && (financeOwnerRead(r) ||
			(r.Method != http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/incentives/awards")))
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return has(scopes, "read")
	}
	if has(scopes, "write") {
		return true
	}
	// DDPortugal ROLE-08 / ROLE-09 (2026-12-30): finance and marketing staff read everything their role
	// allows but change only their own area.
	if has(scopes, "finance") && financeWrite(r.URL.Path) {
		return true
	}
	return has(scopes, "marketing") && marketingWrite(r.URL.Path)
}

// financeOwnerRead: the owner-only views a finance user may also open — profit, incentives and list exports.
// Changing the profit formula, targets or incentive rules, and the full data export, stay with the owner.
func financeOwnerRead(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	p := r.URL.Path
	return strings.HasPrefix(p, "/v1/profit/") || strings.HasSuffix(p, "/profit") ||
		strings.HasPrefix(p, "/v1/incentives/") || strings.HasPrefix(p, "/v1/partner-targets") ||
		(strings.HasPrefix(p, "/v1/export/") && p != "/v1/export/all")
}

// financeWrite: statements, payments, invoices, payment links, booking costs and extras, incentive credits.
func financeWrite(p string) bool {
	for _, pre := range []string{"/v1/folios/", "/v1/corporate/", "/v1/payments/links", "/v1/dunning/run", "/v1/incentives/awards"} {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	if strings.HasPrefix(p, "/v1/partners/") && strings.HasSuffix(p, "/billing") {
		return true // invoicing details (FIN-07)
	}
	return strings.HasPrefix(p, "/v1/bookings/") && strings.Contains(p, "/money")
}

// marketingWrite: leads, campaigns and messages, offers, referrals, follow-ups and the website.
func marketingWrite(p string) bool {
	for _, pre := range []string{"/v1/leads", "/v1/outreach/", "/v1/promos", "/v1/referrals", "/v1/attribution", "/v1/followups/run", "/v1/studio/", "/v1/meta/"} {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	return false
}

// ownerOnly: routes that need the business owner, not just write access.
func ownerOnly(r *http.Request) bool {
	p := r.URL.Path
	switch {
	case r.Method == http.MethodPut && p == "/v1/tenant/autonomy":
		return true
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/v1/clients/") && strings.HasSuffix(p, "/export"):
		return true
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/v1/export/"): // DDPortugal CRM-05/NFR-11
		return true
	case strings.HasPrefix(p, "/v1/profit/") || (p == "/v1/profit-settings" && r.Method != http.MethodGet) || strings.HasSuffix(p, "/profit"): // DDPortugal FIN-03/05
		return true
	case strings.HasPrefix(p, "/v1/incentives/") || strings.HasPrefix(p, "/v1/partner-targets") || (p == "/v1/incentive-settings" && r.Method != http.MethodGet): // DDPortugal INC
		return true
	case r.Method != http.MethodGet && (p == "/v1/kpi-settings" || p == "/v1/privacy-notice" || p == "/v1/integrations/fallbacks"): // DDPortugal KPI-01, NFR-03, NFR-10
		return true
	}
	return false
}

// scopeListHas reports whether scopes cover need ("write" implies "read").
func scopeListHas(scopes []string, need string) bool {
	for _, s := range scopes {
		if s == need || (need == "read" && s == "write") {
			return true
		}
	}
	return false
}

// Middleware enforces presence of a tenant on all /v1/ routes except
// platform-admin, health endpoints, chauffeur trip links (token-authed: the
// HMAC-signed token carries the tenant), and the Stripe webhook (the tenant
// rides in the HMAC-signed event metadata, never the caller's headers).
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		external := viaGateway(r)
		if external && strings.HasPrefix(r.URL.Path, "/v1/platform/") {
			r2, ok := platformAdmin(w, r)
			if !ok {
				return
			}
			next.ServeHTTP(w, r2)
			return
		}
		if tenantScoped(r.URL.Path) {
			id := r.Header.Get("X-Tenant-ID")
			authHeader := r.Header.Get("Authorization")

			// 1. OIDC bearer path (JWT tokens, not API keys).
			if oidcVerifier != nil && oidcVerifier.IsConfigured() && authHeader != "" {
				claims, err := oidcVerifier.Authenticate(r.Context(), authHeader)
				if err != nil {
					// OIDC configured and token invalid/expired → 401
					if err == oidc.ErrExpired {
						httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{
							"error": map[string]string{
								"code":    "token_expired",
								"message": "token expired",
							},
						})
						return
					}
					httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{
						"error": map[string]string{
							"code":    "unauthorized",
							"message": "invalid token",
						},
					})
					return
				}
				if claims != nil && claims.PrimaryRole() == rbac.Partner {
					// Partner desk: like a partner-scoped API key — the
					// business and the partner both come from the token, and
					// only the /v1/partner/* surface is reachable.
					if claims.TenantID == "" || claims.PartnerID == "" || !strings.HasPrefix(r.URL.Path, "/v1/partner/") {
						httpx.WriteError(w, httpx.ErrForbidden)
						return
					}
					ctx := WithTenant(r.Context(), claims.TenantID)
					ctx = context.WithValue(ctx, ctxScopesKey{}, []string{"partner"})
					ctx = context.WithValue(ctx, ctxPartnerKey{}, claims.PartnerID)
					ctx = rbac.WithRole(ctx, rbac.Partner)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
				if claims != nil {
					// Valid OIDC token — map role to scopes and enforce.
					scopes := rbac.ScopesForRole(claims.PrimaryRole())
					if scopes == nil {
						scopes = []string{}
					}
					if !scopeOK(r, scopes) {
						httpx.WriteError(w, httpx.ErrForbidden)
						return
					}
					// The business comes from the token (org_id). Only the
					// operator role chooses one per request (X-Tenant-ID).
					tenant := claims.TenantID
					if claims.PrimaryRole() == rbac.PlatformAdmin {
						tenant = id
					}
					if tenant == "" {
						httpx.WriteError(w, httpx.ErrForbidden)
						return
					}
					ctx := WithTenant(r.Context(), tenant)
					ctx = context.WithValue(ctx, ctxScopesKey{}, scopes)
					if claims.Email != "" {
						ctx = WithActor(ctx, claims.Email)
					} else {
						ctx = WithActor(ctx, claims.Subject)
					}
					ctx = rbac.WithRole(ctx, claims.PrimaryRole())
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
				// claims==nil means header was not a JWT shape — fall through to API key
			}

			// Gateway callers never choose a business by header: only a
			// token or an API key can say which one they act for.
			if external {
				id = ""
			}

			// 2. API-key path (Bearer cek_...).
			if id == "" && keyAuth != nil {
				tid, scopes, partnerID, err := keyAuth(r.Context(), authHeader)
				if errors.Is(err, httpx.ErrUnavailable) {
					httpx.WriteError(w, err)
					return
				}
				if err == nil {
					if partnerID != "" {
						// Phase 56: partner-scoped keys reach ONLY the
						// /v1/partner/* surface — never the tenant API.
						if !strings.HasPrefix(r.URL.Path, "/v1/partner/") || !scopeListHas(scopes, "partner") {
							httpx.WriteError(w, httpx.ErrForbidden)
							return
						}
					} else if !scopeOK(r, scopes) {
						httpx.WriteError(w, httpx.ErrForbidden)
						return
					}
					ctx := context.WithValue(WithTenant(r.Context(), tid), ctxScopesKey{}, scopes)
					ctx = WithActor(ctx, "api-key")
					ctx = context.WithValue(ctx, ctxPartnerKey{}, partnerID)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}
			if id == "" {
				if external {
					writeUnauthorized(w, "unauthorized", "sign-in required")
					return
				}
				httpx.WriteError(w, httpx.ErrForbidden)
				return
			}
			r = r.WithContext(WithTenant(r.Context(), id))
		}
		next.ServeHTTP(w, r)
	})
}

// Package rbac maps Keycloak realm roles to the Concierge Engine
// permission model and provides route-level enforcement helpers.
//
// Realm roles (from realm-concierge.json):
//
//	viewer        → read
//	chauffeur     → read
//	dispatcher    → read + write
//	concierge     → read + write
//	finance       → read + statements, payments, invoices, costs; profit views
//	marketing     → read + leads, campaigns, offers, referrals, website
//	tenant-owner  → read + write + webhooks:manage (full)
//	partner       → partner desk only (/v1/partner/*, token carries partner_id)
//
// The mapping is injected into tenantctx as scopes so the existing
// scopeOK check (read vs write vs webhooks:manage) governs access.
package rbac

import (
	"context"
	"net/http"
	"slices"

	"concierge-engine/services/core-api/internal/httpx"
)

// RoleToScopes maps a Keycloak realm role to the API-key-style scopes it
// confers. An unknown role maps to nil (no access).
var roleToScopes = map[string][]string{
	"viewer":       {"read"},
	"chauffeur":    {"read"},
	"dispatcher":   {"read", "write"},
	"concierge":    {"read", "write"},
	"tenant-owner": {"read", "write", "webhooks:manage"},
	// DDPortugal ROLE-08 / ROLE-09 (2026-12-30): read access plus their own area (see tenantctx.scopeOK).
	"finance":   {"read", "finance"},
	"marketing": {"read", "marketing"},
	// Operator staff: full access, may act for any business (chosen per
	// request) and may use /v1/platform/*.
	PlatformAdmin: {"read", "write", "webhooks:manage"},
	// Partner desk (hotel / referral partner staff): the partner surface
	// only (/v1/partner/*), for the partner named in the token.
	Partner: {"partner"},
}

// Partner is the partner-desk role: a hotel or referral partner's staff.
const Partner = "partner"

// PlatformAdmin is the operator role (not tied to one business).
const PlatformAdmin = "platform-admin"

// ScopesForRole returns the scopes a role confers.
func ScopesForRole(role string) []string {
	return roleToScopes[role]
}

// HasRole reports whether roles contains need.
func HasRole(roles []string, need string) bool {
	return slices.Contains(roles, need)
}

// AllRoles returns the known realm roles (for validation / docs).
func AllRoles() []string {
	return []string{"viewer", "chauffeur", "dispatcher", "concierge", "finance", "marketing", "tenant-owner", PlatformAdmin, Partner}
}

// RoleFromContext returns the first role stored by the OIDC middleware.
// It is a convenience helper for handlers that need role-aware behaviour.
func RoleFromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxRoleKey{}).(string)
	return v
}

type ctxRoleKey struct{}

// WithRole attaches the primary role to a context. Used by the OIDC
// integration after a successful token verification.
func WithRole(ctx context.Context, role string) context.Context {
	return context.WithValue(ctx, ctxRoleKey{}, role)
}

// RequireRole returns an http.Handler middleware that rejects requests
// whose authenticated role is not one of the allowed roles. It is
// intended for routes that need explicit role gating beyond the
// read/write scope check (e.g. platform admin endpoints).
func RequireRole(allowed ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			role := RoleFromContext(r.Context())
			if role == "" {
				// No role in context means the request came through the API-key
				// or X-Tenant-ID path. API keys already passed scopeOK;
				// internal/X-Tenant-ID paths have full access.
				next.ServeHTTP(w, r)
				return
			}
			for _, a := range allowed {
				if role == a {
					next.ServeHTTP(w, r)
					return
				}
			}
			httpx.WriteError(w, httpx.ErrForbidden)
		})
	}
}

// RequireAdmin is a convenience wrapper that allows only tenant-owner.
func RequireAdmin(next http.Handler) http.Handler {
	return RequireRole("tenant-owner")(next)
}

// RequireWrite is a convenience wrapper that allows dispatcher, concierge,
// and tenant-owner (any role that confers write scope).
func RequireWrite(next http.Handler) http.Handler {
	return RequireRole("dispatcher", "concierge", "tenant-owner")(next)
}

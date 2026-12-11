# Keycloak OIDC Bearer Authentication

Concierge Engine supports Keycloak as the primary identity provider for the
`core-api` monolith. When enabled, JWT bearer tokens from the `concierge`
realm are verified at the edge (RS256 via JWKS) and claims mapped to tenant
context + RBAC roles. The existing API-key path (`Bearer cek_...`) stays
available as a fallback for service accounts and third-party integrations.

## Env-gated activation

All Keycloak settings are optional. When **no issuer is configured** the OIDC
path is completely inactive and the API-key auth path governs (honest, logged
at startup).

| Variable | Default | Purpose |
|----------|---------|---------|
| `CE_KEYCLOAK_ISSUER` | *(empty)* | Realm URL, e.g. `https://keycloak.example.com/realms/concierge`. Empty = OIDC disabled. |
| `CE_KEYCLOAK_AUDIENCE` | `core-api` | Expected `aud` claim; must match the Keycloak client ID. |
| `CE_KEYCLOAK_JWKS_TTL_MIN` | `15` | JWKS cache TTL in minutes. The cache is refreshed in the background before expiry. |

## Token claims (realm-concierge.json)

The realm defines five realm roles. The verifier maps them to the existing
API-key-style scope model so the same `read` / `write` / `webhooks:manage`
gates apply:

| Realm role | Scopes conferred |
|------------|------------------|
| `viewer` | `read` |
| `chauffeur` | `read` |
| `dispatcher` | `read`, `write` |
| `concierge` | `read`, `write` |
| `tenant-owner` | `read`, `write`, `webhooks:manage` |

The token must carry the following claims (injected by Keycloak mappers
configured in `infra/keycloak/realm-concierge.json`):

- `iss` — issuer URL (validated against `CE_KEYCLOAK_ISSUER`)
- `aud` — audience (validated against `CE_KEYCLOAK_AUDIENCE`)
- `exp` — expiry (enforced, clock-skew tolerant to ~0s because it is wall-clock)
- `org_id` — mapped to `tenantctx` (the tenant ID for row-level filtering)
- `org_name` — preserved for audit / display
- `role` — primary realm role (liveryOS pair pattern; falls back to `realm_access.roles`)
- `sub`, `email` — identity fields

## Auth resolution order

`tenantctx.Middleware` resolves credentials in this order:

1. **OIDC bearer** — if `CE_KEYCLOAK_ISSUER` is set and the `Authorization`
   header looks like a JWT (three base64url segments), it is verified.
   - **Valid** → tenant + scopes populated from claims, request proceeds.
   - **Invalid / expired** → `401 Unauthorized`. Never falls through to
     anonymous or API-key auth.
2. **API key** — if OIDC is inactive or the header is not a JWT shape,
   the existing `Bearer cek_...` path runs.
   - **Valid** → tenant + scopes from the key record.
   - **Invalid** → `403 Forbidden`.
3. **X-Tenant-ID header** — internal/trusted-path (e.g. APISIX-terminated
   OIDC). Full access, no scope gating.
4. **No credentials** → `403 Forbidden`.

## JWKS caching

On startup the verifier fetches the realm's `/protocol/openid-connect/certs`
endpoint. Keys are cached with the configured TTL and refreshed in a
background goroutine before expiry. If a request arrives with an unknown `kid`
after a Keycloak key rotation, the cache is refreshed synchronously once per
request burst (rate-limited by the mutex).

## Fail-closed behaviour

- **Keycloak not configured** → OIDC middleware is a no-op; API keys work
  exactly as before.
- **Keycloak configured but unreachable** → first JWKS fetch fails at startup
  (logged). The first request with a JWT triggers a synchronous fetch; if that
  also fails the request gets `401`.
- **Token malformed / tampered / wrong issuer / wrong audience / expired** →
  `401`.
- **Valid token but role lacks required scope** → `403` (same as an
  under-scoped API key).

## Service-account fallback

Long-lived service accounts (CI pipelines, partner ETL jobs) should continue
using API keys (`cek_...`). OIDC tokens are intended for interactive console
users and chauffeur-app sessions backed by Keycloak.

## Realm claim mismatches

The verifier currently expects `role` as a top-level string claim (liveryOS
pair pattern). Keycloak's default mapper emits `realm_access.roles` as a
string array. The implementation falls back to `realm_access.roles[0]` when
`role` is absent, but operators should configure a dedicated "role" protocol
mapper in Keycloak for deterministic single-role semantics.

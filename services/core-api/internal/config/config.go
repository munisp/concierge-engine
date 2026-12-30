package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	ListenAddr       string
	StoreKind        string // "memory" (default) | "pg"
	DatabaseURL      string
	PolicyEngineURL  string // Rust policy engine (guardrails)
	LedgerAdapterURL string // Rust TigerBeetle adapter
	MojaloopURL      string // Rust FSPIOP adapter (Phase 2 payouts)
	AvinodeURL       string // charter supply adapter; empty = disabled
	AvinodeKey       string
	FieldKeyB64      string // CE_FIELD_KEY: 32-byte base64, VIP field encryption
	TripSecret       string // CE_TRIP_SECRET: chauffeur magic-link HMAC
	PublicBase       string // public base URL for adapter callbacks
	StripeKey        string // CE_STRIPE_KEY: secret key; empty = sandbox links
	StripeBase       string // CE_STRIPE_BASE_URL override (tests/sandbox)
	StripeWHSec      string // CE_STRIPE_WEBHOOK_SECRET: webhook signature
	PaystackKey      string // CE_PAYSTACK_KEY: secret key; empty = disabled
	PaystackBase     string // CE_PAYSTACK_BASE_URL: override (tests)
	AmadeusBase      string // CE_AMADEUS_BASE_URL: default test.api.amadeus.com
	AmadeusID        string // CE_AMADEUS_CLIENT_ID; empty = mock GDS
	AmadeusSecret    string // CE_AMADEUS_CLIENT_SECRET
	AgentURL         string // CE_AGENT_URL: concierge-agent (case AI assist); empty = core rules only
	WhatsAppURL      string // CE_WHATSAPP_ADAPTER_URL: outbound channel for case replies; empty = draft-only
	EmailURL         string // CE_EMAIL_ADAPTER_URL: Phase 39 email channel adapter; empty = record-only
	OperatorPhone    string // CE_OPERATOR_PHONE: operator WhatsApp for reply-failure alerts; empty = events only
	GeocodeURL       string // CE_GEOCODE_URL: Nominatim-compatible geocoder; empty = built-in gazetteer
	GeocodeKey       string // CE_GEOCODE_API_KEY
	ConsoleBase      string // CE_CONSOLE_BASE: console SPA public origin (SEO CTA links); empty = same-origin
	// PayoutCallbackSecret (CE_PAYOUT_CALLBACK_SECRET) authenticates Mojaloop
	// adapter callbacks via X-Callback-Secret (Phase 48); empty = dev mode.
	PayoutCallbackSecret string
	// BlobAdapterURL (CE_BLOB_ADAPTER_URL) wires Apache OpenDAL media
	// storage via the blob-adapter sidecar (Phase 49). Empty = legacy
	// inline store (postgres bytea / memory).
	BlobAdapterURL string
	// Phase 59: signature ride soundscapes provider. Empty URL = disabled;
	// generation degrades honestly to curated playlists.
	MusicProvider string // CE_MUSIC_PROVIDER: mubert | beatoven | musicgen
	MusicURL      string // CE_MUSIC_ADAPTER_URL
	MusicKey      string // CE_MUSIC_API_KEY
	// CE_WEBHOOK_ROTATION_WINDOW_HOURS: dual-secret signing window after a
	// webhook secret rotation; default 24 (domain.WebhookRotationWindow).
	WebhookRotationWindowHours int
	// Phase 50: edge rate limits (requests/sec + burst per bucket).
	// CE_RATE_LIMIT=off disables the limiter entirely (load tests, dev).
	RatePublicRPS   float64 // CE_RATE_PUBLIC_RPS, default 30 (per source IP, anonymous)
	RatePublicBurst int     // CE_RATE_PUBLIC_BURST, default 60
	RateTenantRPS   float64 // CE_RATE_TENANT_RPS, default 200 (per tenant)
	RateTenantBurst int     // CE_RATE_TENANT_BURST, default 400
	RateLimitOff    bool    // CE_RATE_LIMIT=off
	// Phase AD/AE: LiveryOS event subscription. Empty = seam unwired, the
	// /webhooks/liveryos route is absent (fail closed by omission).
	LiveryOSWebhookSecret string // CE_LIVERYOS_WEBHOOK_SECRET
	// LiveryOS tenant label -> CE business id, for events not tied to a
	// farmed-in booking (fleet leads, incidents on LiveryOS-own rides).
	// CE_LIVERYOS_TENANT_MAP="lagos_vip:<uuid>,lisboa_prime:<uuid>".
	LiveryOSTenantMap map[string]string
	// Per-business LiveryOS connection (own partner key + market), e.g. a
	// Portuguese business booking in EUR through lisboa_prime while the
	// rest use the default key/market above. Secret (holds keys):
	// CE_LIVERYOS_BUSINESS_LINKS="<business-id>=PT:<key>;<business-id>=NG:<key>".
	LiveryOSBusinessLinks map[string]LiveryOSLink
	// Phase AG: farm-in partner edge (demand side). All three or none;
	// empty URL = svc.FarmIn nil and the routes answer 503 honestly.
	LiveryOSPartnerURL string // CE_LIVERYOS_PARTNER_URL (https only)
	LiveryOSPartnerKey string // CE_LIVERYOS_PARTNER_KEY (scoped: quotes.request, bookings.create)
	// 2026-12-30: shared secret for LiveryOS's POST /api/platform/fleets, which gives each approved business
	// its own fleet + key. Empty = businesses are not connected automatically.
	LiveryOSProvisionSecret string // CE_LIVERYOS_PROVISION_SECRET
	LiveryOSMarket     string // CE_LIVERYOS_MARKET (PT|NG)
	LiveryOSPartnerCA  string // CE_LIVERYOS_PARTNER_CA — PEM file for private-CA deployments
	// Keycloak OIDC integration (CE_KEYCLOAK_ISSUER). Empty = inactive;
	// API-key auth governs. When set, JWT bearer tokens are verified
	// against the realm's JWKS endpoint and claims mapped to tenant+role.
	KeycloakIssuer     string // e.g. https://keycloak.example.com/realms/concierge
	KeycloakAudience   string // e.g. core-api
	KeycloakJWKSTTLMin int    // CE_KEYCLOAK_JWKS_TTL_MIN, default 15
	KeycloakJWKSURL    string // CE_KEYCLOAK_JWKS_URL: fetch signing keys here (e.g. in-cluster) instead of issuer+/certs
	// Business-owner logins for New business / Register your business (2026-12-30): the realm's registrar
	// service account. CE_KC_ADMIN_URL is Keycloak's base (in-cluster), the realm comes from the issuer.
	KCAdminURL, KCRegistrarID, KCRegistrarSecret string
	// CE_GATEWAY_HEADER: a header the public gateway always sets on what it
	// forwards. Requests carrying it must authenticate (Keycloak token or API
	// key) and cannot choose a business with X-Tenant-ID; in-cluster callers
	// (no header) keep the X-Tenant-ID path. Empty = off.
	GatewayHeader string
	// OpenSearch general search (Gap 2). Empty = search routes answer 503.
	OpenSearchURL   string // CE_OPENSEARCH_URL
	OpenSearchIndex string // CE_OPENSEARCH_INDEX, default "concierge"
	// SMS / push channel adapters (Gap 4). Empty = record-only / not configured.
	SMSURL  string // CE_SMS_ADAPTER_URL (Twilio-class)
	PushURL string // CE_PUSH_ADAPTER_URL (FCM-class)
	// Phase ML: ML scoring service (fraud gate, demand hints). Empty = disabled.
	MLURL   string // CE_ML_URL
	ETABase string // CE_ETA_BASE_URL: OSRM-compatible routing engine
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func Load() Config {
	return Config{
		ListenAddr:                 getenv("CE_LISTEN_ADDR", ":8000"),
		StoreKind:                  getenv("CE_STORE", "memory"),
		DatabaseURL:                getenv("DATABASE_URL", "postgres://concierge:concierge@localhost:5432/concierge?sslmode=disable"),
		PolicyEngineURL:            getenv("CE_POLICY_ENGINE_URL", "http://localhost:8200"),
		LedgerAdapterURL:           getenv("CE_LEDGER_ADAPTER_URL", "http://localhost:8210"),
		MojaloopURL:                getenv("CE_MOJALOOP_ADAPTER_URL", "http://localhost:8220"),
		AvinodeURL:                 getenv("CE_AVINODE_BASE_URL", ""),
		AvinodeKey:                 getenv("CE_AVINODE_API_KEY", ""),
		FieldKeyB64:                getenv("CE_FIELD_KEY", ""),
		TripSecret:                 getenv("CE_TRIP_SECRET", ""),
		PublicBase:                 getenv("CE_PUBLIC_BASE_URL", "http://localhost:8000"),
		StripeKey:                  getenv("CE_STRIPE_KEY", ""),
		StripeBase:                 getenv("CE_STRIPE_BASE_URL", ""),
		StripeWHSec:                getenv("CE_STRIPE_WEBHOOK_SECRET", ""),
		PaystackKey:                getenv("CE_PAYSTACK_KEY", ""),
		PaystackBase:               getenv("CE_PAYSTACK_BASE_URL", ""),
		AmadeusBase:                getenv("CE_AMADEUS_BASE_URL", ""),
		AmadeusID:                  getenv("CE_AMADEUS_CLIENT_ID", ""),
		AmadeusSecret:              getenv("CE_AMADEUS_CLIENT_SECRET", ""),
		AgentURL:                   getenv("CE_AGENT_URL", "http://localhost:8100"),
		WhatsAppURL:                getenv("CE_WHATSAPP_ADAPTER_URL", ""),
		EmailURL:                   getenv("CE_EMAIL_ADAPTER_URL", ""),
		OperatorPhone:              getenv("CE_OPERATOR_PHONE", ""),
		GeocodeURL:                 getenv("CE_GEOCODE_URL", ""),
		GeocodeKey:                 getenv("CE_GEOCODE_API_KEY", ""),
		ConsoleBase:                getenv("CE_CONSOLE_BASE", ""),
		MusicProvider:              getenv("CE_MUSIC_PROVIDER", ""),
		MusicURL:                   getenv("CE_MUSIC_ADAPTER_URL", ""),
		MusicKey:                   getenv("CE_MUSIC_API_KEY", ""),
		LiveryOSWebhookSecret:      getenv("CE_LIVERYOS_WEBHOOK_SECRET", ""),
		LiveryOSTenantMap:          parseTenantMap(getenv("CE_LIVERYOS_TENANT_MAP", "")),
		LiveryOSBusinessLinks:      parseBusinessLinks(getenv("CE_LIVERYOS_BUSINESS_LINKS", "")),
		LiveryOSPartnerURL:         getenv("CE_LIVERYOS_PARTNER_URL", ""),
		LiveryOSPartnerKey:         getenv("CE_LIVERYOS_PARTNER_KEY", ""),
		LiveryOSProvisionSecret:    getenv("CE_LIVERYOS_PROVISION_SECRET", ""),
		LiveryOSMarket:             getenv("CE_LIVERYOS_MARKET", "PT"),
		LiveryOSPartnerCA:          getenv("CE_LIVERYOS_PARTNER_CA", ""),
		PayoutCallbackSecret:       getenv("CE_PAYOUT_CALLBACK_SECRET", ""),
		BlobAdapterURL:             getenv("CE_BLOB_ADAPTER_URL", ""),
		WebhookRotationWindowHours: getenvInt("CE_WEBHOOK_ROTATION_WINDOW_HOURS", 24),
		RatePublicRPS:              getenvFloat("CE_RATE_PUBLIC_RPS", 30),
		RatePublicBurst:            getenvInt("CE_RATE_PUBLIC_BURST", 60),
		RateTenantRPS:              getenvFloat("CE_RATE_TENANT_RPS", 200),
		RateTenantBurst:            getenvInt("CE_RATE_TENANT_BURST", 400),
		RateLimitOff:               getenv("CE_RATE_LIMIT", "") == "off",
		KeycloakIssuer:             getenv("CE_KEYCLOAK_ISSUER", ""),
		KeycloakAudience:           getenv("CE_KEYCLOAK_AUDIENCE", "core-api"),
		KeycloakJWKSTTLMin:         getenvInt("CE_KEYCLOAK_JWKS_TTL_MIN", 15),
		KeycloakJWKSURL:            getenv("CE_KEYCLOAK_JWKS_URL", ""),
		KCAdminURL:                 getenv("CE_KC_ADMIN_URL", ""),
		KCRegistrarID:              getenv("CE_KC_REGISTRAR_ID", "concierge-registrar"),
		KCRegistrarSecret:          getenv("CE_KC_REGISTRAR_SECRET", ""),
		GatewayHeader:              getenv("CE_GATEWAY_HEADER", ""),
		OpenSearchURL:              getenv("CE_OPENSEARCH_URL", ""),
		OpenSearchIndex:            getenv("CE_OPENSEARCH_INDEX", "concierge"),
		SMSURL:                     getenv("CE_SMS_ADAPTER_URL", ""),
		PushURL:                    getenv("CE_PUSH_ADAPTER_URL", ""),
		MLURL:                      getenv("CE_ML_URL", ""),
		ETABase:                    getenv("CE_ETA_BASE_URL", ""),
	}
}

func getenvInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func getenvFloat(k string, def float64) float64 {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 {
			return n
		}
	}
	return def
}

// parseTenantMap reads "label:id,label:id"; malformed pairs are dropped.
func parseTenantMap(v string) map[string]string {
	out := map[string]string{}
	for _, pair := range strings.Split(v, ",") {
		label, id, ok := strings.Cut(strings.TrimSpace(pair), ":")
		if ok && strings.TrimSpace(label) != "" && strings.TrimSpace(id) != "" {
			out[strings.TrimSpace(label)] = strings.TrimSpace(id)
		}
	}
	return out
}

// LiveryOSLink is one business's own LiveryOS partner connection.
type LiveryOSLink struct {
	Market string // PT | NG
	Key    string
}

// parseBusinessLinks reads "id=MARKET:key;id=MARKET:key"; malformed
// entries are dropped (the business then uses the default connection).
func parseBusinessLinks(v string) map[string]LiveryOSLink {
	out := map[string]LiveryOSLink{}
	for _, entry := range strings.Split(v, ";") {
		id, rest, ok := strings.Cut(strings.TrimSpace(entry), "=")
		if !ok {
			continue
		}
		market, key, ok := strings.Cut(rest, ":")
		id, market, key = strings.TrimSpace(id), strings.TrimSpace(market), strings.TrimSpace(key)
		if ok && id != "" && market != "" && key != "" {
			out[id] = LiveryOSLink{Market: market, Key: key}
		}
	}
	return out
}

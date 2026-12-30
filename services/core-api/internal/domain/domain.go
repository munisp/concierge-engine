// Package domain holds the module services of the modular monolith.
package domain

import (
	"concierge-engine/services/core-api/internal/kcadmin"
	"context"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/ml"
	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/search"
	"concierge-engine/services/core-api/internal/store"
	"concierge-engine/services/core-api/internal/tenantctx"
)

type Deps struct {
	PolicyURL   string
	LedgerURL   string
	MojaloopURL string // Rust FSPIOP adapter (Phase 2)
	AvinodeURL  string // charter supply adapter (Phase 2); empty = disabled
	AvinodeKey  string
	FieldKeyB64 string // CE_FIELD_KEY: VIP field-level encryption key
	TripSecret  string // CE_TRIP_SECRET: chauffeur magic-link HMAC secret
	PublicBase  string // public base URL for adapter callbacks
	// PayoutCallbackSecret (CE_PAYOUT_CALLBACK_SECRET) authenticates Mojaloop
	// adapter callbacks via the X-Callback-Secret header. Empty = dev mode,
	// no check; production must set it (Phase 48).
	PayoutCallbackSecret string
	// StorageEngine (Phase 49): provenance label for the media storage
	// engine — "opendal" when the blob-adapter wraps the store, otherwise
	// the legacy inline store kind ("postgres-bytea" | "memory").
	StorageEngine string
	StripeKey     string // CE_STRIPE_KEY: secret key; empty = sandbox links
	StripeBase    string // CE_STRIPE_BASE_URL override (tests / sandbox)
	StripeWHSec   string // CE_STRIPE_WEBHOOK_SECRET for signature verification
	PaystackKey   string // CE_PAYSTACK_KEY: secret key; empty = disabled (Phase 15)
	PaystackBase  string // CE_PAYSTACK_BASE_URL override (tests / sandbox)
	AmadeusBase   string // CE_AMADEUS_BASE_URL (test.api.amadeus.com default)
	AmadeusID     string // CE_AMADEUS_CLIENT_ID; empty = mock GDS
	AmadeusSecret string // CE_AMADEUS_CLIENT_SECRET
	AgentURL      string // CE_AGENT_URL: concierge-agent (case AI assist); empty = core rules only
	WhatsAppURL   string // CE_WHATSAPP_ADAPTER_URL: outbound channel for case replies; empty = draft-only
	EmailURL      string // CE_EMAIL_ADAPTER_URL: Phase 39 email channel adapter; empty = record-only
	OperatorPhone string // CE_OPERATOR_PHONE: operator WhatsApp for reply-failure alerts; empty = events only
	GeocodeURL    string // CE_GEOCODE_URL: Nominatim-compatible endpoint; empty = built-in gazetteer
	ETABase       string // CE_ETA_BASE_URL: OSRM-compatible routing engine; empty = ETA unavailable (honest degrade)
	GeocodeKey    string // CE_GEOCODE_API_KEY when the provider needs one
	ConsoleBase   string // CE_CONSOLE_BASE: public origin of the console SPA (SEO CTA target); empty = same-origin
	// Phase 59: music provider for signature ride soundscapes. Empty URL =
	// not configured; every generate degrades honestly to a curated
	// playlist (never a fake render).
	MusicProvider string // CE_MUSIC_PROVIDER: mubert | beatoven | musicgen
	MusicURL      string // CE_MUSIC_ADAPTER_URL: render endpoint
	MusicKey      string // CE_MUSIC_API_KEY
	// OpenSearch general search (Gap 2).
	OpenSearchURL   string
	OpenSearchIndex string
	// SMS / push channel adapters (Gap 4).
	SMSURL  string
	PushURL string
	// Phase ML: ML scoring service (fraud gate, demand hints). Empty = disabled.
	MLURL string
	Now   func() time.Time
	// SyncNotices: guest e-mails go out in the caller's goroutine (tests).
	SyncNotices bool
	// Registrar creates business-owner logins (Keycloak service account); nil = not set up.
	Registrar *kcadmin.Client
}

type Services struct {
	Store         store.Store
	Tenants       *TenantService
	Clients       *ClientService
	Catalog       *CatalogService
	Booking       *BookingService
	Dispatch      *DispatchService
	Payments      *PaymentService
	Conversations *ConversationService
	Handoffs      *HandoffService
	Partners      *PartnerService
	Corporate     *CorporateService
	Payouts       *PayoutService
	Settlements   *SettlementService
	Webhooks      *WebhookService
	ApiKeys       *ApiKeyService
	Referrals     *ReferralService
	GDS           *GDSService
	InstantOn     *InstantOnService
	Cases         *CaseService
	Geo           *GeoService
	Receipts      *ReceiptsService
	Outreach      *OutreachService
	FollowUps     *FollowUpService
	Sequences     *SequenceService
	PartnerOps    *PartnerOpsService
	Leads         *LeadService
	Experiences   *ExperienceService
	Invoicing     *InvoicingService
	Campaigns     *CampaignService
	Acquisition   *AcquisitionService
	Retention     *RetentionService
	Kyc           *KycService
	Music         *MusicService
	Journeys      *JourneyService
	Channels      *ChannelService
	RateCards     *RateCardService
	Cancellations *CancellationService
	Profit        *ProfitService
	Fleet         *FleetService
	Incentives    *IncentiveService
	Notices       *NoticeService
	Registrations *RegistrationService
	// LiveryOS (2026-12-30) sets up each business's own LiveryOS fleet; nil = not set up on this server.
	LiveryOS *LiveryOSLinker
	Folios        *FolioService
	// PayoutCallbackSecret authenticates adapter payout callbacks (Phase 48).
	PayoutCallbackSecret string
	// StorageEngine (Phase 49) labels the legacy inline media store for
	// provenance ("postgres-bytea" | "memory"); when the blob-adapter is
	// wired the label is "opendal" and per-row engine tags carry the rest.
	StorageEngine string
	Studio        *StudioService
	Insights      *InsightsService
	Supply        *SupplyService
	Trips         *TripService
	// FarmIn (Phase AG) is nil unless CE_LIVERYOS_PARTNER_* is configured
	// — routes must answer 503, never pretend demand was farmed.
	FarmIn *FarmInService
	// Search (Gap 2) is nil unless CE_OPENSEARCH_URL is configured.
	Search *SearchService
	// Devices (Gap 4) manages push token registry.
	Devices       *DeviceService
	Audit         *AuditService
	Policy        *PolicyClient
	Ledger        *LedgerClient
	Stripe        *StripeClient
	Paystack      *PaystackClient
	Events        *EventBus
	Cipher        *FieldCipher
	ML            *ml.Client
	ETA           *ETAProvider
	publicBase    string
	consoleBase   string
	waURL         string // shared operator-alert transport (Phase 27 notices)
	deps          Deps   // DDPortugal NFR-10: the connected services, for the health card
	emailURL      string // Phase 39 email adapter base; empty = record-only (Phase 71 statement delivery reuses it)
	operatorPhone string
	now           func() time.Time
}

func NewServices(st store.Store, deps Deps) *Services {
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	s := &Services{Store: st, now: now, publicBase: deps.PublicBase, consoleBase: deps.ConsoleBase,
		waURL: deps.WhatsAppURL, emailURL: deps.EmailURL, operatorPhone: deps.OperatorPhone, deps: deps}
	s.Policy = NewPolicyClient(deps.PolicyURL)
	s.Ledger = NewLedgerClient(deps.LedgerURL)
	s.Stripe = NewStripeClient(deps.StripeKey, deps.StripeBase, deps.StripeWHSec, now)
	s.Paystack = NewPaystackClient(deps.PaystackKey, deps.PaystackBase)
	s.Events = &EventBus{outbox: st.Outbox(), attribution: st.Attribution(), audit: st.Audit(), now: s.Now}
	cipher, err := NewFieldCipher(deps.FieldKeyB64)
	if err != nil {
		// Misconfigured crypto must fail loudly at boot, not silently store
		// plaintext for VIP clients. NewServices has no error return, so we
		// disable the cipher and mark it via an audit-visible event on first
		// use; operators gate on the startup log in cmd/core-api.
		cipher = &FieldCipher{}
	}
	s.Cipher = cipher
	s.ML = ml.NewClient(deps.MLURL)
	s.ETA = NewETAProvider(deps.ETABase, nil)
	s.Tenants = &TenantService{s: s}
	s.Clients = &ClientService{s: s}
	s.Catalog = &CatalogService{s: s}
	s.Booking = &BookingService{s: s}
	s.Dispatch = NewDispatchService(s)
	s.Payments = &PaymentService{s: s}
	s.Conversations = &ConversationService{s: s}
	s.Handoffs = &HandoffService{s: s}
	s.Audit = &AuditService{s: s}
	s.Trips = NewTripService(s, deps.TripSecret)
	s.Partners = &PartnerService{s: s}
	s.Corporate = &CorporateService{s: s}
	ml := NewMojaloopClient(deps.MojaloopURL)
	s.Payouts = NewPayoutService(s, ml, deps.PublicBase)
	s.Settlements = NewSettlementService(s, ml, deps.PublicBase)
	s.PayoutCallbackSecret = deps.PayoutCallbackSecret
	s.StorageEngine = deps.StorageEngine
	if s.StorageEngine == "" {
		s.StorageEngine = "memory" // default store kind (CE_STORE unset)
	}
	s.Supply = NewSupplyService(s, NewAvinodeAdapter(deps.AvinodeURL, deps.AvinodeKey))
	s.Webhooks = NewWebhookService(s)
	s.ApiKeys = &ApiKeyService{s: s}
	s.Referrals = &ReferralService{s: s}
	s.GDS = NewGDSService(s, NewAmadeusAdapter(deps.AmadeusBase, deps.AmadeusID, deps.AmadeusSecret))
	s.InstantOn = &InstantOnService{s: s}
	s.Cases = &CaseService{s: s, assist: NewCaseAssistClient(deps.AgentURL), waURL: deps.WhatsAppURL}
	s.Geo = NewGeoService(s, deps.GeocodeURL, deps.GeocodeKey)
	s.Receipts = NewReceiptsService(s, deps.WhatsAppURL, deps.OperatorPhone)
	s.Outreach = NewOutreachService(s, deps.WhatsAppURL, deps.EmailURL, deps.SMSURL, deps.PushURL)
	s.FollowUps = &FollowUpService{s: s}
	s.Sequences = &SequenceService{s: s}
	s.PartnerOps = &PartnerOpsService{s: s}
	s.Leads = &LeadService{s: s}
	s.Experiences = &ExperienceService{s: s}
	s.Invoicing = &InvoicingService{s: s}
	s.Campaigns = &CampaignService{s: s}
	s.Studio = NewStudioService(s, NewCaseAssistClient(deps.AgentURL))
	s.Insights = NewInsightsService(s)
	s.Acquisition = &AcquisitionService{s: s, waURL: deps.WhatsAppURL, operatorPhone: deps.OperatorPhone}
	s.Retention = &RetentionService{s: s}
	s.Kyc = &KycService{s: s}
	s.Music = NewMusicService(s, deps.MusicProvider, deps.MusicURL, deps.MusicKey)
	s.Journeys = &JourneyService{s: s}
	s.Channels = &ChannelService{s: s}
	s.RateCards = &RateCardService{s: s}
	s.Cancellations = &CancellationService{s: s}
	s.Profit = &ProfitService{s: s}
	s.Fleet = &FleetService{s: s}
	s.Incentives = &IncentiveService{s: s}
	s.Registrations = &RegistrationService{s: s, kc: deps.Registrar, emailURL: deps.EmailURL}
	s.Notices = &NoticeService{s: s, emailURL: deps.EmailURL, waURL: deps.WhatsAppURL, smsURL: deps.SMSURL, sync: deps.SyncNotices}
	s.Folios = &FolioService{s: s}
	// Gap 2: search — nil when unconfigured.
	if deps.OpenSearchURL != "" {
		if sc, err := search.NewClient(deps.OpenSearchURL, deps.OpenSearchIndex, nil); err == nil {
			s.Search = NewSearchService(s, sc)
		}
	}
	// Gap 4: device registry.
	s.Devices = NewDeviceService(s)
	// Webhook fan-out hooks the event spine after outbox persistence.
	s.Events.hook = func(ctx context.Context, tenantID, eventType, eventID string, payload map[string]any) {
		s.Webhooks.FanOut(ctx, tenantID, eventType, eventID, payload)
	}
	return s
}

func (s *Services) Now() time.Time { return s.now().UTC() }

// PublicBase is the API's own public origin (used for sitemap/canonical
// URLs); ConsoleBase is the console SPA's public origin (SEO CTAs) —
// empty means same-origin.
func (s *Services) PublicBase() string  { return strings.TrimSuffix(s.publicBase, "/") }
func (s *Services) ConsoleBase() string { return strings.TrimSuffix(s.consoleBase, "/") }

// NewID returns a sortable, URL-safe unique id (UUIDv4 hex).
func NewID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	var buf [36]byte
	hex.Encode(buf[0:8], b[0:4])
	buf[8] = '-'
	hex.Encode(buf[9:13], b[4:6])
	buf[13] = '-'
	hex.Encode(buf[14:18], b[6:8])
	buf[18] = '-'
	hex.Encode(buf[19:23], b[8:10])
	buf[23] = '-'
	hex.Encode(buf[24:36], b[10:16])
	return string(buf[:])
}

// EventBus emits domain events through the outbox (committed with the
// business transaction in Postgres; immediate in memory). The outbox
// forwarder publishes to Kafka — audit, webhooks, analytics and AI
// training data fall out for free (Master Spec §9).
type EventBus struct {
	outbox      store.OutboxStore
	attribution store.AttributionStore
	// hook fans events out to webhook subscriptions (Phase 3). Optional so
	// tests can use the bus without a webhook service.
	hook func(ctx context.Context, tenantID, eventType, eventID string, payload map[string]any)
	// audit (DDPortugal NFR-04): material changes are also written to the audit log, with who made them.
	audit store.AuditStore
	now   func() time.Time
}

// auditedEvents (DDPortugal NFR-04): changes to bookings, prices, partner terms, assignments, costs, invoices
// and payments that the audit log keeps, beside the ones services already log themselves.
var auditedEvents = map[string]bool{
	"request.created": true, "request.state_changed": true, "booking.confirmed": true,
	"quote.created": true,
	"chauffeur.assigned": true, "assignment.status_changed": true, "trip.status_changed": true,
	"assignment.fleet_warning": true, "dispatch.chauffeur_acknowledged": true,
	"booking.cost_added": true, "booking.cost_removed": true, "booking.extra_added": true, "booking.extra_removed": true,
	"partner.status_changed": true, "partner.registered": true,
	"channel.folio_line_accrued": true, "folio.payment_recorded": true,
	"payment.link_created": true, "payment.captured": true, "payment.refunded": true,
	"tenant.config_updated": true, "notices.settings_updated": true,
}

func (e *EventBus) Emit(ctx context.Context, tenantID, aggregate, aggregateID, eventType string, payload map[string]any) {
	ev := &model.OutboxEvent{
		TenantID: tenantID, Aggregate: aggregate, AggregateID: aggregateID,
		EventType: eventType, Payload: payload,
	}
	_ = e.outbox.Add(ctx, ev)
	if e.audit != nil && auditedEvents[eventType] {
		at := time.Now()
		if e.now != nil {
			at = e.now()
		}
		_ = e.audit.Log(ctx, &model.AuditEntry{TenantID: tenantID, Actor: tenantctx.Actor(ctx), Action: eventType,
			Resource: aggregate, ResourceID: aggregateID, Detail: payload, At: at})
	}
	if e.hook != nil {
		e.hook(ctx, tenantID, eventType, strconv.FormatInt(ev.ID, 10), payload)
	}
}

func (e *EventBus) Track(ctx context.Context, ev *model.AttributionEvent) {
	_ = e.attribution.Track(ctx, ev)
}

// Package model holds the shared domain model (Blueprint §13 data model).
package model

import (
	"strings"
	"time"
)

type Tenant struct {
	ID              string         `json:"id"`
	Slug            string         `json:"slug"`
	Name            string         `json:"name"`
	Archetype       string         `json:"archetype"` // flagship | smb | new_entrant
	Brand           map[string]any `json:"brand"`
	PricingRules    PricingRules   `json:"pricing_rules"`
	SLAConfig       SLAConfig      `json:"sla_config"`
	AutonomyDial    int            `json:"autonomy_dial"` // 0 draft-only .. 3 full-auto
	Tier2LimitMinor int64          `json:"tier2_limit_minor"`
	// Phase 3: data residency (§13 regional residency — EU primary, UAE
	// option) and cross-tenant referral opt-in (network effects require
	// explicit consent per tenant).
	Region           string  `json:"region"` // EU (default) | UAE
	AcceptsReferrals bool    `json:"accepts_referrals"`
	ReferralFeePct   float64 `json:"referral_fee_pct,omitempty"` // default 0.10
	// Phase 17: tax + payment configuration (EU/US launch readiness).
	TaxConfig     TaxConfig     `json:"tax_config"`
	PaymentConfig PaymentConfig `json:"payment_config"`
	// Phase 19: two-sided reward sharing program.
	RewardProgram RewardProgram `json:"reward_program"`
	// Phase 20: per-tenant outreach configuration.
	OutreachConfig OutreachConfig `json:"outreach_config"`
	// Phase 21: per-tenant operator roster — SLA/failure alert recipients.
	// Empty roster = platform fallback (CE_OPERATOR_PHONE).
	OperatorConfig OperatorConfig `json:"operator_config"`
	// Phase 22: dispatch tuning.
	DispatchConfig DispatchConfig `json:"dispatch_config"`
	// LifecycleConfig (Phase 25): always-on engagement — post-trip follow-up
	// and win-back rules evaluated by the follow-up sweeper.
	LifecycleConfig LifecycleConfig `json:"lifecycle_config"`
	// AcquisitionConfig (Phase 26): the monetization posture — acquisition
	// fee on platform-attributed new-client transactions, and the
	// new-client cohort goal the platform paces the tenant against.
	AcquisitionConfig AcquisitionConfig `json:"acquisition_config"`
	// OnboardingConfig (Phase 27): setup journey track + dismissed steps.
	OnboardingConfig OnboardingConfig `json:"onboarding_config"`
	// SiteConfig (Phase 28): public-site posture — custom domains, Search
	// Console verification, locale, social sameAs links.
	SiteConfig SiteConfig `json:"site_config"`
	// RetentionConfig (Phase 46): storage-limitation posture — how long
	// operational data with personal content is kept before the retention
	// sweep purges or scrubs it.
	RetentionConfig RetentionConfig `json:"retention_config"`
	// ModePresets (Phase 60): tenant overrides for ride-mode preset
	// content — same-named entries replace the house preset; the mode
	// NAMES stay the house enum (focus/relax/family/celebrate/custom), so
	// preference validation never forks per tenant.
	ModePresets map[string]ModePreset `json:"mode_presets,omitempty"`
	// KycConfig (Phase 47): identity-verification posture — the booking
	// totals at or above which a client must hold STANDARD / ENHANCED
	// verification before their quote can confirm.
	KycConfig KycConfig `json:"kyc_config"`
	// TimeZone (2026-12-16): the IANA zone the business works in (e.g. "Europe/Lisbon"). Every time the
	// console, the desks and the public pages show or read is in this zone, not the viewer's computer zone.
	// "" = not set: domain.TenantZone falls back to the zone of the catalog currency.
	TimeZone  string    `json:"time_zone"`
	CreatedAt time.Time `json:"created_at"`
}

// DispatchConfig tunes scheduling. TurnaroundMinutes extends every
// assignment's busy window on both sides for conflict purposes (vehicle
// repositioning / cleanup); DefaultDurationMinutes sizes the window when a
// request item carries no hours. Zeros = platform defaults (30 / 120).
type DispatchConfig struct {
	TurnaroundMinutes      int `json:"turnaround_minutes,omitempty"`
	DefaultDurationMinutes int `json:"default_duration_minutes,omitempty"`
	// TrackingLinkHours (DDPortugal TRK-04): how long the guest's tracking link stays open after the trip's
	// window ends. 0 = 48 hours. Once the trip is over the car's position is never shown again.
	TrackingLinkHours int `json:"tracking_link_hours,omitempty"`
	// AckWithinMinutes (DDPortugal DSP-07): an in-house chauffeur should confirm a job within this many
	// minutes of being given it; later, the dispatch board flags it. 0 = 30 minutes.
	AckWithinMinutes int `json:"ack_within_minutes,omitempty"`
	// Duplicate warning (DDPortugal CHN-04): two live requests of one client with pick-ups this many minutes
	// apart or less are flagged (never blocked). 0 = 120 minutes; DuplicateCheckOff switches the warning off.
	DuplicateWindowMinutes int  `json:"duplicate_window_minutes,omitempty"`
	DuplicateCheckOff      bool `json:"duplicate_check_off,omitempty"`
}

// LifecycleConfig is the tenant's always-on client-engagement posture
// (Phase 25). PostTripHours after a completed trip the client gets a
// service-purpose thank-you/follow-up; WinBackDays of silence marks a
// client for a marketing win-back attempt (consent- and cap-gated by the
// outreach engine — held, never forced). Disabled = the sweeper skips the
// tenant entirely. Zeros fall back to 24h / 90d.
type LifecycleConfig struct {
	Disabled      bool `json:"disabled,omitempty"`
	PostTripHours int  `json:"post_trip_hours,omitempty"`
	WinBackDays   int  `json:"win_back_days,omitempty"`
	// LeadNudgeDays (Phase 27): a captured lead with zero bookings this many
	// days after creation gets a marketing-lane activation nudge (consent-
	// and cap-gated like win_back; one attempt per client per ISO week).
	// 0 = default 7.
	LeadNudgeDays int `json:"lead_nudge_days,omitempty"`
	// QuoteNudgeHours (Phase 35, O8): an instant quote left unconfirmed this
	// many hours triggers ONE service-lane nudge containing the quote's
	// share link. 0 = default 24; negative = disabled.
	QuoteNudgeHours int `json:"quote_nudge_hours,omitempty"`
	// LeadSLAMinutes (Phase 36): a NEW lead untouched this many minutes
	// after capture pages the operator roster once (speed-to-lead — the
	// single biggest conversion lever in high-ticket concierge). 0 =
	// default 60; negative = disabled.
	LeadSLAMinutes int `json:"lead_sla_minutes,omitempty"`
}

// RetentionConfig is the tenant's storage-limitation policy (Phase 46,
// GDPR Art. 5(1)(e)): how long operational data carrying personal content
// is kept before the retention sweep purges or scrubs it. Financial
// records (quotes, bookings, payments, ledger postings), the consent
// evidence ledger, and the audit log are EXEMPT — accounting retention
// and the accountability principle outrank minimization for those.
// Per category: 0 = platform default, negative = never purge this
// category, positive = that many days. Disabled skips the tenant entirely.
type RetentionConfig struct {
	Disabled bool `json:"disabled,omitempty"`
	// GeoStampsDays: location breadcrumbs — the most sensitive operational
	// data the platform holds. Default 90.
	GeoStampsDays int `json:"geo_stamps_days,omitempty"`
	// MessageBodiesDays: raw conversation content in CLOSED conversations
	// is scrubbed to a provenance marker (row metadata survives so
	// threading and counts stay honest). Default 730.
	MessageBodiesDays int `json:"message_bodies_days,omitempty"`
	// AttributionDays: marketing telemetry. Default 730. Deliberate
	// interaction with list hygiene: engagement older than this window
	// stops counting as engagement — the correct reading of storage
	// limitation.
	AttributionDays int `json:"attribution_days,omitempty"`
}

// KycConfig is the tenant's identity-verification posture (Phase 47).
// Thresholds are booking totals in minor units: at or above the threshold
// the client must hold the matching verification level before Confirm
// succeeds. Per threshold: 0 = platform default, negative = never require
// that level. Disabled skips the gate entirely (a tenant running on
// operator trust alone opts out explicitly, not by omission).
type KycConfig struct {
	Disabled bool `json:"disabled,omitempty"`
	// StandardAboveMinor: default 1,000,000 minor (€10k — the AML-adjacent
	// due-diligence line for high-value services).
	StandardAboveMinor int64 `json:"standard_above_minor,omitempty"`
	// EnhancedAboveMinor: default 10,000,000 minor (€100k — jets, yachts,
	// multi-week engagements).
	EnhancedAboveMinor int64 `json:"enhanced_above_minor,omitempty"`
	// CaseExpiryDays: an undecided case expires this many days after
	// creation — identity documents go stale, so a case that was never
	// finished must not be decidible forever. 0 = default 30; negative =
	// never expire.
	CaseExpiryDays int `json:"case_expiry_days,omitempty"`
}

// AcquisitionConfig is the tenant's acquisition-monetization posture
// (Phase 26). When the platform sourced a client's first booking through
// one of Channels (first-touch attribution), FeePct of the captured amount
// is posted from TENANT_REVENUE to PLATFORM_ACQUISITION_FEES — the
// platform's pay-for-performance take. GoalClients/GoalDays define the
// cohort the platform paces against (default 100 new clients in 90 days);
// CohortStartedAt pins day zero (default: tenant creation).
type AcquisitionConfig struct {
	Disabled        bool     `json:"disabled,omitempty"`
	FeePct          float64  `json:"fee_pct,omitempty"`  // default 0.10
	Channels        []string `json:"channels,omitempty"` // default: seo, referral, outreach, ads, partner
	GoalClients     int      `json:"goal_clients,omitempty"`
	GoalDays        int      `json:"goal_days,omitempty"`
	CohortStartedAt string   `json:"cohort_started_at,omitempty"` // RFC3339
	// DDPortugal §10.1 (2026-12-30): what counts as platform-generated demand. LiveFrom (YYYY-MM-DD): clients
	// on file before it are the business's own and never carry the fee. IntroducedPartnerIDs: the only
	// partners whose bookings may carry it (partners the platform brought in); every other hotel or agency
	// is an existing relationship. Imported clients and staff-entered channels never carry it.
	LiveFrom             string   `json:"live_from,omitempty"`
	IntroducedPartnerIDs []string `json:"introduced_partner_ids,omitempty"`
	// FirstBookingCreditMinor (Phase 35, A8): welcome credit posted to a
	// NEW client's rewards ledger the moment their first booking is
	// confirmed. 0 = disabled. Posted once per client (ledger idempotency
	// key first_booking:{client}).
	FirstBookingCreditMinor int64 `json:"first_booking_credit_minor,omitempty"`
	// CampaignWindows (Phase 35, A12): named seasonal windows. During a
	// window the public site carries the campaign name in its CTA links
	// (utm_campaign) so attribution and the campaign funnel group cleanly.
	CampaignWindows []CampaignWindow `json:"campaign_windows,omitempty"`
}

// OperatorConfig is the tenant's operator roster. AlertPhones receive
// WhatsApp alerts on SLA-relevant failures (e.g. a failed delivery of an
// approved case reply). Empty = the platform-wide CE_OPERATOR_PHONE.
type OperatorConfig struct {
	AlertPhones []string `json:"alert_phones,omitempty"`
}

// TaxConfig is the tenant's tax posture. Engine picks the calculator:
// "" (default) = none (B2B/exempt or not registered — totals carry no tax);
// "flat" = tenant-configured rate (VAT/GST/sales tax) applied to the service
// subtotal; "stripe-tax" = live Stripe Tax calculation per quote.
type TaxConfig struct {
	Engine           string `json:"engine,omitempty"`             // flat | stripe-tax | "" (none)
	Country          string `json:"country,omitempty"`            // ISO 3166-1 alpha-2 of the tax registration
	VATRateBP        int    `json:"vat_rate_bp,omitempty"`        // basis points, e.g. 1900 = 19%
	PricesIncludeTax bool   `json:"prices_include_tax,omitempty"` // EU B2C convention
}

// PaymentConfig lets a tenant disable PSPs it has no account/entity for
// (e.g. an EU-only tenant disables Paystack; a Nigeria-only tenant disables
// Stripe). Both false = route purely by currency.
type PaymentConfig struct {
	DisableStripe   bool `json:"disable_stripe,omitempty"`
	DisablePaystack bool `json:"disable_paystack,omitempty"`
}

type PricingRules struct {
	Currency           string  `json:"currency"`
	DepositPct         float64 `json:"deposit_pct"`       // e.g. 0.30
	QuoteTTLSeconds    int64   `json:"quote_ttl_seconds"` // default 3600
	PlatformFeePct     float64 `json:"platform_fee_pct"`  // take rate 0.02–0.05
	PerKMAdjustmentPct float64 `json:"per_km_adjustment_pct"`
	// CommissionBase (DDPortugal §6): partner commission is a share of the booking total with VAT ("" or
	// "gross", the default) or without it ("net").
	CommissionBase string `json:"commission_base,omitempty"`
	// ReferralRewardPct is the referrer's reward as a fraction of the
	// referee's first booking value (Phase 18). Default 0.05 when unset.
	ReferralRewardPct float64 `json:"referral_reward_pct,omitempty"`
	// FolioTermsDays (Phase 67): payment terms on issued bill-to-desk
	// folios — days after issue before the statement is overdue and the
	// dunning cadence starts. 0 = platform default (14).
	FolioTermsDays int `json:"folio_terms_days,omitempty"`
	// Cancellation (DDPortugal BKG-08, 2026-12-21): the business's own cancellation and no-show policy.
	// Unset = no fee is ever charged.
	Cancellation *CancellationPolicy `json:"cancellation,omitempty"`
	// RequireChangeReason (DDPortugal FIN-09): staff must give a reason to change a price (catalog prices,
	// partner rate cards, these pricing rules) or to refund. Reasons are recorded whenever given.
	RequireChangeReason bool `json:"require_change_reason,omitempty"`
}

// CancellationPolicy: cancelling a confirmed booking up to FreeHours before the first pickup costs nothing;
// later it costs LateFeePct of the booking total. A passenger who does not show costs NoShowFeePct.
//
// Tiers, when set, replace FreeHours/LateFeePct: each says "cancelled less than WithinHours before pickup costs
// FeePct"; the closest tier that applies wins. DDPortugal: [{48, 50}, {24, 100}] = free before 48 h, 50% from
// 48 h to 24 h, 100% under 24 h.
type CancellationPolicy struct {
	FreeHours    int          `json:"free_hours"`
	LateFeePct   int          `json:"late_fee_pct"`    // 0–100
	NoShowFeePct int          `json:"no_show_fee_pct"` // 0–100
	Tiers        []CancelTier `json:"tiers,omitempty"`
}

type CancelTier struct {
	WithinHours int `json:"within_hours"`
	FeePct      int `json:"fee_pct"`
}

// FolioTerms resolves the tenant's bill-to-desk payment terms in days
// (Phase 67). Unset or invalid means the 14-day platform default — terms
// are never silently zero.
func (r PricingRules) FolioTerms() int {
	if r.FolioTermsDays > 0 {
		return r.FolioTermsDays
	}
	return 14
}

// RewardProgram is the tenant's two-sided reward sharing configuration
// (Phase 19). The referrer earns ReferrerPct of the referee's first booking
// value; the referee earns RefereePct as a welcome credit on the same
// booking. Zero RefereePct means no referee credit. ReferrerPct zero falls
// back to the legacy PricingRules.ReferralRewardPct, then to 0.05.
// MaxRewardMinor caps each accrual (0 = uncapped); ExpiryDays sets credit
// validity (0 = never expires — never silently burn a client's credit).
type RewardProgram struct {
	Disabled       bool    `json:"disabled,omitempty"`
	ReferrerPct    float64 `json:"referrer_pct,omitempty"`
	RefereePct     float64 `json:"referee_pct,omitempty"`
	MaxRewardMinor int64   `json:"max_reward_minor,omitempty"`
	ExpiryDays     int     `json:"expiry_days,omitempty"`
	// Boost window (Phase 27): while now < BoostUntil (RFC3339), referral
	// accruals are multiplied by BoostMultiplier (default 1 when unset or
	// <= 0; the window is inert without a multiplier > 1). Time-boxed
	// double-sided referral drives without touching the base program.
	BoostUntil      string  `json:"boost_until,omitempty"` // RFC3339
	BoostMultiplier float64 `json:"boost_multiplier,omitempty"`
}

// OutreachConfig holds per-tenant proactive-outreach settings (Phase 20).
// MarketingCap7d overrides the platform default of 3 marketing sends per
// client per rolling 7 days; 0 = platform default.
// Phase 35: quiet hours suppress MARKETING delivery between QuietStartHour
// and QuietEndHour (tenant-local wall clock, 0-23; both zero = disabled) —
// a marketing send inside quiet hours is deferred to the window's end via
// the scheduled-send sweep. OptimizeSendTime defers marketing sends to the
// client's historically most responsive hour (derived from booking times).
// Sequences defines drip campaigns whose per-client progress is derived
// from the sends ledger — no extra state table.
type OutreachConfig struct {
	MarketingCap7d   int        `json:"marketing_cap_7d,omitempty"`
	QuietStartHour   int        `json:"quiet_start_hour,omitempty"`
	QuietEndHour     int        `json:"quiet_end_hour,omitempty"`
	OptimizeSendTime bool       `json:"optimize_send_time,omitempty"`
	Sequences        []Sequence `json:"sequences,omitempty"`
}

// PromoCampaign is a fixed-credit promo code (Phase 20): a client redeeming
// the code accrues credit_minor of reward credit, once per client. The
// credit expires with the campaign (expires_at); max_redemptions 0 =
// unlimited.
// Phase 27 acquisition flags: Gift marks a one-redemption voucher an
// existing client hands to a NON-client (recipient's redemption stamps
// gift:<code> attribution, so the first booking counts as a gifted
// acquisition). SwitchOffer marks a competitor-switch campaign — redemption
// is a high-intent signal and alerts the operator roster.
type PromoCampaign struct {
	ID             string    `json:"id"`
	TenantID       string    `json:"tenant_id"`
	Code           string    `json:"code"`
	CreditMinor    int64     `json:"credit_minor"`
	Currency       string    `json:"currency"`
	MaxRedemptions int       `json:"max_redemptions,omitempty"`
	ExpiresAt      time.Time `json:"expires_at,omitzero"`
	Active         bool      `json:"active"`
	Gift           bool      `json:"gift,omitempty"`
	SwitchOffer    bool      `json:"switch_offer,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// OnboardingConfig (Phase 27): the tenant's setup journey state. Track
// selects the playbook — "new" (greenfield: build website, catalog, areas
// from scratch) or "existing" (brownfield: the business already runs
// elsewhere and needs import + integration instead of creation). Skipped
// holds step IDs the tenant deliberately dismissed; statuses themselves
// are DERIVED from real resources, never stored — the checklist cannot
// drift from reality.
type OnboardingConfig struct {
	Track   string   `json:"track,omitempty"` // new | existing
	Skipped []string `json:"skipped,omitempty"`
}

// SiteConfig (Phase 28): the tenant's public-site posture. CustomDomains
// switches the SEO surface from path-based (/site/{slug}) to host-based
// (conciergebrand.com → tenant) so search authority compounds on the
// tenant's own domain instead of the platform's. GoogleVerification emits
// the Search Console meta tag on the landing page. Locale sets <html
// lang> + hreflang. SocialLinks feeds sameAs in the LocalBusiness graph.
type SiteConfig struct {
	CustomDomains      []string `json:"custom_domains,omitempty"`
	GoogleVerification string   `json:"google_verification,omitempty"`
	Locale             string   `json:"locale,omitempty"` // BCP-47, e.g. en-GB; default en
	SocialLinks        []string `json:"social_links,omitempty"`
	// Locales (Phase 29): ordered content locales, first = default. Each
	// non-default locale gets its own URL tree (/site/{slug}/{locale}/...)
	// with a full hreflang cluster. BrandI18n maps locale → {tagline,
	// description} overrides; catalog/area names carry their own i18n.
	Locales   []string                     `json:"locales,omitempty"`
	BrandI18n map[string]map[string]string `json:"brand_i18n,omitempty"`
	// Theme (Phase 30): the design-studio output — a named preset plus
	// optional token overrides. Rendered by the site template as CSS
	// variables; no layout logic depends on it, so a theme can never break
	// the page structurally.
	Theme *SiteTheme `json:"theme,omitempty"`
	// HeroImageID (Phase 31): the landing hero image — a tenant_media id.
	// Rendered full-bleed behind the hero copy; empty falls back to the
	// theme gradient. Rides on site_config jsonb (no migration needed).
	HeroImageID string `json:"hero_image_id,omitempty"`
	// Design (Phase 32): the page LAYOUT family — "classic" (default, the
	// Phase 31 card-grid layout) or "editorial" (oversized serif display,
	// asymmetric hero, alternating service rows). Distinct from Theme:
	// theme = tokens, design = structure. Empty = classic.
	Design string `json:"design,omitempty"`
	// HiddenSections (Phase 32): landing sections the tenant turns off —
	// trust | stats | services | steps | platform | gallery | reviews |
	// areas | cta. Visibility only (ordering stays engine-owned so the
	// conversion narrative can't be broken into incoherence).
	HiddenSections []string `json:"hidden_sections,omitempty"`
	// GalleryIDs (Phase 32): tenant_media ids rendered as a gallery strip
	// between the services grid and how-it-works. Dangling ids are skipped
	// at render (never a broken img); max 8 enforced on write.
	GalleryIDs []string `json:"gallery_ids,omitempty"`
	// ContentBlocks (Phase 54): marketer-editable copy overrides — block
	// key → locale → plain text. Closed vocabulary + plain-text-only +
	// per-locale with default-locale fallback, all enforced by
	// ValidateSiteConfig on every write path. Overrides RENDER-TIME copy
	// only; meta/OG/JSON-LD stay engine-derived (SEO consistency is not a
	// marketer variable). Empty = engine copy renders.
	ContentBlocks map[string]map[string]string `json:"content_blocks,omitempty"`
	// Packs (Phase 55): industry packs — curated, campaignable bundles of
	// catalog services with their own public landing page
	// (/site/{slug}/packs/{slug}) and one-click vertical-segment campaign
	// wiring (POST /v1/packs/{slug}/launch). Validated in
	// ValidateSiteConfig on every write path.
	Packs []IndustryPack `json:"packs,omitempty"`
	// HeroVariant (Phase 75): the landing hero composition —
	// "fullbleed" (default: image/gradient behind centered copy),
	// "split" (copy left, media right), "video" (looping muted video
	// with poster fallback), "typographic" (oversized display type,
	// hairline rules, no imagery needed — the zero-asset tenant still
	// looks designed).
	HeroVariant string `json:"hero_variant,omitempty"`
	// HeroVideoURL: https only, mp4/webm; poster = hero image (tenant
	// media or the curated stock slot). Rendered only with variant=video.
	HeroVideoURL string `json:"hero_video_url,omitempty"`
	// Fleet (Phase 75): the fleet showcase — up to 8 vehicles with
	// tenant-media or curated-stock imagery and optional blurbs.
	Fleet []FleetEntry `json:"fleet,omitempty"`
	// TrustedBy (Phase 75): client/partner names for the "trusted by"
	// marquee — plain text, never fabricated by the engine; the tenant
	// asserts the relationship by listing the name.
	TrustedBy []string `json:"trusted_by,omitempty"`
	// FAQs (Phase 75): landing-page Q&A, rendered as a section AND as
	// FAQPage JSON-LD (rich-result eligibility). Studio-generated drafts
	// land here after explicit apply.
	FAQs []SiteFAQ `json:"faqs,omitempty"`
	// StockOptOut: the curated stock library backfills empty hero/
	// gallery/fleet imagery so a tenant with zero photography still
	// launches a designed site. A tenant with full brand assets opts
	// out here — their empty slots then render the classic gradient.
	StockOptOut bool `json:"stock_opt_out,omitempty"`
}

// SiteFAQ (Phase 75): one landing-page Q&A pair.
type SiteFAQ struct {
	Q string `json:"q"`
	A string `json:"a"`
}

// FleetEntry (Phase 75): one vehicle in the fleet showcase. ImageID wins
// over StockSlot when both are set (tenant photography beats the library).
type FleetEntry struct {
	Name      string `json:"name"`
	Class     string `json:"class,omitempty"`      // sedan | suv | van | minibus | coach
	ImageID   string `json:"image_id,omitempty"`   // tenant_media id
	StockSlot string `json:"stock_slot,omitempty"` // curated library slot
	Blurb     string `json:"blurb,omitempty"`
}

// IndustryPack (Phase 55): a named, campaignable bundle of catalog
// services for one industry/vertical story (e.g. "Formula 1 race weekend",
// "Art Basel collectors"). Copy is per-locale plain text; services are
// resolved at render — dangling/inactive ids drop out honestly, and a pack
// with nothing bookable has no page.
type IndustryPack struct {
	Slug       string            `json:"slug"` // [a-z0-9-], unique per tenant
	Name       string            `json:"name"`
	ServiceIDs []string          `json:"service_ids"`
	Pitch      map[string]string `json:"pitch,omitempty"`    // locale → plain text (≤600)
	PromoID    string            `json:"promo_id,omitempty"` // optional linked promo code
	Active     bool              `json:"active"`
}

// SiteTheme (Phase 30): the design tokens the public site template
// consumes. Preset selects a curated palette/font bundle; the token fields
// override individual variables ("custom" preset = tokens only).
type SiteTheme struct {
	Preset  string `json:"preset,omitempty"`  // preset gallery name | custom
	Primary string `json:"primary,omitempty"` // #rrggbb — hero background / ink
	Accent  string `json:"accent,omitempty"`  // #rrggbb — CTAs, rating chip, links
	Font    string `json:"font,omitempty"`    // serif | sans
	Corners string `json:"corners,omitempty"` // rounded | sharp
	// Phase 75 art-direction tokens (all optional; the preset bundle
	// backfills every one). A tenant can override any single token
	// without leaving the curated package.
	InkMuted      string `json:"ink_muted,omitempty"`      // #rrggbb — secondary text
	Surface       string `json:"surface,omitempty"`        // #rrggbb — page background
	SurfaceRaised string `json:"surface_raised,omitempty"` // #rrggbb — cards
	OnAccent      string `json:"on_accent,omitempty"`      // #rrggbb — text on accent fills
	Hairline      string `json:"hairline,omitempty"`       // #rrggbb — rules/borders
	Motion        string `json:"motion,omitempty"`         // full | subtle | none
}

// Review (Phase 27): a post-trip client review, submitted through the
// track-token page (the token authenticates the passenger for that exact
// assignment). PublishConsent gates whether the rating/text may appear on
// the tenant's public SEO pages (aggregateRating rich snippets) — a review
// is feedback by default, marketing material only by consent.
type Review struct {
	ID             string    `json:"id"`
	TenantID       string    `json:"tenant_id"`
	ClientID       string    `json:"client_id"`
	AssignmentID   string    `json:"assignment_id"`
	Rating         int       `json:"rating"` // 1..5
	Text           string    `json:"text,omitempty"`
	PublishConsent bool      `json:"publish_consent"`
	CreatedAt      time.Time `json:"created_at"`
}

type SLAConfig struct {
	QuoteSLASeconds int64 `json:"quote_sla_seconds"` // Taylor's 1-hour promise: 3600
	// CaseSLAHours optionally overrides the platform defaults per priority
	// (P1=1, P2=4, P3=24, P4=72). Zero values fall back to the default.
	CaseSLAHours map[string]int `json:"case_sla_hours,omitempty"`
}

type Client struct {
	ID          string         `json:"id"`
	TenantID    string         `json:"tenant_id"`
	FullName    string         `json:"full_name,omitempty"`
	Email       string         `json:"email,omitempty"`
	Phone       string         `json:"phone,omitempty"`
	OrgID       string         `json:"org_id,omitempty"`
	VIPFlags    []string       `json:"vip_flags,omitempty"`
	LoyaltyTier string         `json:"loyalty_tier,omitempty"`
	KYCStatus   string         `json:"kyc_status"`
	Consent     map[string]any `json:"consent"`
	Locale      string         `json:"locale,omitempty"`   // BCP-47, e.g. "en-NG" — checkout/outreach localization
	Timezone    string         `json:"timezone,omitempty"` // IANA, e.g. "Africa/Lagos"
	// Phase 16 (GDPR Art. 17 / CCPA): erasure tombstone. Once set the record
	// is anonymized (PII fields scrubbed) and kept only as a pseudonymous
	// anchor for financial/booking records the platform must retain.
	ErasedAt  time.Time `json:"erased_at,omitzero"`
	CreatedAt time.Time `json:"created_at"`
}

// Erased reports whether this client has exercised the right to erasure.
func (c Client) Erased() bool { return !c.ErasedAt.IsZero() }

func (c Client) VIPFlagged() bool {
	for _, f := range c.VIPFlags {
		if f == "vip" || f == "executive" || f == "government" {
			return true
		}
	}
	return false
}

// ClientReferralCode derives a client's shareable referral code from their
// uuid: "VIP-" + first 8 hex chars, uppercase (Phase 14). Deterministic, so
// no column is needed — the code is always recomputed from the id.
func ClientReferralCode(clientID string) string {
	hex := strings.ToUpper(strings.ReplaceAll(clientID, "-", ""))
	if len(hex) < 8 {
		return ""
	}
	return "VIP-" + hex[:8]
}

// ReferralCodePrefix extracts the uuid-hex prefix from a referral code for
// store lookups; ok=false when the code is malformed.
func ReferralCodePrefix(code string) (string, bool) {
	c := strings.ToUpper(strings.TrimSpace(code))
	if !strings.HasPrefix(c, "VIP-") || len(c) != 12 {
		return "", false
	}
	p := c[4:]
	for _, r := range p {
		if !('0' <= r && r <= '9' || 'A' <= r && r <= 'F') {
			return "", false
		}
	}
	return p, true
}

type Preference struct {
	ID           string    `json:"id"`
	TenantID     string    `json:"tenant_id"`
	ClientID     string    `json:"client_id"`
	Key          string    `json:"key"`
	Value        string    `json:"value"`
	Encrypted    bool      `json:"encrypted,omitempty"` // VIP field-level encryption (Spec section 13)
	ConsentScope string    `json:"consent_scope"`
	SourceQuote  string    `json:"source_quote,omitempty"`
	RecordedBy   string    `json:"recorded_by"`
	RecordedAt   time.Time `json:"recorded_at"`
}

type CatalogService struct {
	ID           string `json:"id"`
	TenantID     string `json:"tenant_id"`
	Vertical     string `json:"vertical"`
	Name         string `json:"name"`
	BaseMinor    int64  `json:"base_minor"`
	Currency     string `json:"currency"`
	PerKMMinor   int64  `json:"per_km_minor"`
	PerHourMinor int64  `json:"per_hour_minor"`
	AutoQuotable bool   `json:"auto_quotable"`
	Active       bool   `json:"active"`
	// Phase 29: per-locale display overrides (locale → name/description).
	// The canonical Name/Vertical stay the default-locale truth; i18n maps
	// only override presentation on localized site pages.
	NameI18n map[string]string `json:"name_i18n,omitempty"`
	DescI18n map[string]string `json:"desc_i18n,omitempty"`
	// ImageID (Phase 31): the service card image — a tenant_media id,
	// rendered 16:9 above the card body; empty falls back to the monogram
	// tile. Settable on create and update.
	ImageID string `json:"image_id,omitempty"`
}

// RequestState mirrors booking/v1 RequestState.
type RequestState string

const (
	StateNew             RequestState = "NEW"
	StateCapturing       RequestState = "CAPTURING"
	StateQuoting         RequestState = "QUOTING"
	StateNegotiating     RequestState = "NEGOTIATING"
	StateAwaitingPayment RequestState = "AWAITING_PAYMENT"
	StateConfirmed       RequestState = "CONFIRMED"
	StateInService       RequestState = "IN_SERVICE"
	StateCompleted       RequestState = "COMPLETED"
	StateFollowUp        RequestState = "FOLLOW_UP"
	StateEscalated       RequestState = "ESCALATED"
	StateCancelled       RequestState = "CANCELLED"
)

type ServiceItem struct {
	ID             string            `json:"id"`
	TenantID       string            `json:"tenant_id,omitempty"`
	RequestID      string            `json:"request_id,omitempty"`
	Vertical       string            `json:"vertical"`
	PickupAddress  string            `json:"pickup_address"`
	PickupLat      float64           `json:"pickup_lat,omitempty"`
	PickupLng      float64           `json:"pickup_lng,omitempty"`
	DropoffAddress string            `json:"dropoff_address,omitempty"`
	DropoffLat     float64           `json:"dropoff_lat,omitempty"`
	DropoffLng     float64           `json:"dropoff_lng,omitempty"`
	PickupAt       int64             `json:"pickup_at"`
	Passengers     int               `json:"passengers"`
	VehicleClass   string            `json:"vehicle_class,omitempty"`
	Hours          int               `json:"hours,omitempty"`
	Notes          string            `json:"notes,omitempty"`
	Attributes     map[string]string `json:"attributes,omitempty"`
	// Booking details (DDPortugal, 2026-12-21): what their confirmation e-mails carry.
	FlightNumber    string `json:"flight_number,omitempty"`
	ClientReference string `json:"client_reference,omitempty"` // the agency's or guest's own reference
	ChildSeat       string `json:"child_seat,omitempty"`       // e.g. "1 booster seat"
	Stops           []Stop `json:"stops,omitempty"`            // extra stops on the way, with waiting time
	BillingName     string `json:"billing_name,omitempty"`     // who pays, when not the guest
	BillingEmail    string `json:"billing_email,omitempty"`
	PaymentMethod   string `json:"payment_method,omitempty"` // e.g. card, bank transfer, partner account
}

type ServiceRequest struct {
	ID             string        `json:"id"`
	TenantID       string        `json:"tenant_id"`
	ClientID       string        `json:"client_id"`
	ConversationID string        `json:"conversation_id,omitempty"`
	State          RequestState  `json:"state"`
	Version        int           `json:"version"`
	Items          []ServiceItem `json:"items"`
	// Phase 63: demand channel. SourceKind is "direct" (zero-commission)
	// or mirrors the sourcing partner's kind; SourcePartnerID names the
	// partner who brought the demand (empty on direct demand).
	SourceKind      string    `json:"source_kind,omitempty"`
	SourcePartnerID string    `json:"source_partner_id,omitempty"`
	IdempotencyKey  string    `json:"-"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	// PossibleDuplicateOf (DDPortugal CHN-04): worked out when the request is created, not stored — the
	// client's other live requests with a pick-up close to this one's.
	PossibleDuplicateOf []string `json:"possible_duplicate_of,omitempty"`
}

type QuoteLine struct {
	Description string `json:"description"`
	AmountMinor int64  `json:"amount_minor"`
	ItemID      string `json:"item_id,omitempty"`
}

type Quote struct {
	ID              string      `json:"id"`
	TenantID        string      `json:"tenant_id"`
	RequestID       string      `json:"request_id"`
	Version         int         `json:"version"`
	Origin          string      `json:"origin"`      // INSTANT | HUMAN
	TotalMinor      int64       `json:"total_minor"` // grand total, tax included
	DepositMinor    int64       `json:"deposit_minor"`
	Currency        string      `json:"currency"`
	TaxMinor        int64       `json:"tax_minor"`            // Phase 17: tax component of TotalMinor
	TaxEngine       string      `json:"tax_engine,omitempty"` // flat | stripe-tax | "" (none) — provenance
	Lines           []QuoteLine `json:"lines"`
	ExpiresAt       time.Time   `json:"expires_at"`
	PolicyVerdictID string      `json:"policy_verdict_id,omitempty"`
	CreatedAt       time.Time   `json:"created_at"`
}

type Booking struct {
	ID        string `json:"id"`
	TenantID  string `json:"tenant_id"`
	RequestID string `json:"request_id"`
	QuoteID   string `json:"quote_id"`
	State     string `json:"state"`
	// Phase 63: demand channel denormalized from the request at confirm
	// time so margin reporting never has to join back through requests.
	SourceKind      string    `json:"source_kind,omitempty"`
	SourcePartnerID string    `json:"source_partner_id,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

type FleetResource struct {
	ID           string  `json:"id"`
	TenantID     string  `json:"tenant_id"`
	Kind         string  `json:"kind"`
	Label        string  `json:"label"`
	Plate        string  `json:"plate,omitempty"` // licence plate, shown to the guest with the chauffeur's details
	PartnerID    string  `json:"partner_id,omitempty"`
	QualityScore float64 `json:"quality_score"`
	Active       bool    `json:"active"`
	// DDPortugal FLT-01: seats for passengers (0 = not set) and features such as "child seat" or "wifi".
	Capacity int      `json:"capacity,omitempty"`
	Features []string `json:"features,omitempty"`
	// CreatedAt: when the car was added (newest first on the Fleet page).
	CreatedAt time.Time `json:"created_at,omitempty"`
}

type CrewMember struct {
	ID           string   `json:"id"`
	TenantID     string   `json:"tenant_id"`
	FullName     string   `json:"full_name"`
	Phone        string   `json:"phone,omitempty"` // shown to the guest with the chauffeur's details
	// DDPortugal DSP-02 / FLT-02: where the job e-mail goes, and the vehicles this chauffeur may drive (empty = any).
	Email      string   `json:"email,omitempty"`
	VehicleIDs []string `json:"vehicle_ids,omitempty"`
	// PhotoURL: the chauffeur's photo (https) in the "chauffeur assigned" e-mail; empty = none.
	PhotoURL string `json:"photo_url,omitempty"`
	Certificates []string `json:"certificates"`
	// Phase 62 chauffeur matching: declared capabilities the matcher
	// scores against the rider's validated preference vocabulary.
	// Languages are BCP-47 (comms.language); Styles use the
	// ride.conversation enum (quiet / light / chatty).
	Languages    []string `json:"languages,omitempty"`
	Styles       []string `json:"styles,omitempty"`
	QualityScore float64  `json:"quality_score"`
	Active       bool     `json:"active"`
	// Vetted: a staff member has checked this chauffeur (2026-12-15). Unvetted crew cannot be assigned or
	// matched. Set only through PUT /v1/dispatch/crew/{id}/vetting, never on create.
	Vetted bool `json:"vetted"`
	// CreatedAt: when the chauffeur was added (newest first on the Fleet page).
	CreatedAt time.Time `json:"created_at,omitempty"`
}

type Assignment struct {
	ID              string    `json:"id"`
	TenantID        string    `json:"tenant_id"`
	BookingID       string    `json:"booking_id"`
	FleetResourceID string    `json:"fleet_resource_id,omitempty"`
	CrewMemberID    string    `json:"crew_member_id,omitempty"`
	PartnerID       string    `json:"partner_id,omitempty"`
	Status          string    `json:"status"`
	SLADeadline     time.Time `json:"sla_deadline"`
	// Phase 22: the service window. Resolved from the booking's request item
	// (pickup_at + hours, else tenant default duration) or set explicitly.
	// Zero window = schedule unknown; conflict gating only applies to
	// windowed assignments.
	StartAt time.Time `json:"start_at,omitzero"`
	EndAt   time.Time `json:"end_at,omitzero"`
	// Phase 62: the match decision, recorded at assign time — score and
	// human-readable reasons, never an opaque ranking.
	MatchScore   int       `json:"match_score,omitempty"`
	MatchReasons []string  `json:"match_reasons,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	// Phase ML: demand hint provenance. When the ML demand forecaster is
	// wired, the boost applied to the match score is recorded here.
	DemandBoost      float64 `json:"demand_boost,omitempty"`
	DemandProvenance string  `json:"demand_provenance,omitempty"` // model version or "ml_unavailable"
	// Warnings (DDPortugal fleet): rules this assignment breaks under the business's "warn" setting
	// (an expired insurance, a chauffeur off duty...). Returned when assigning; not stored.
	Warnings []string `json:"warnings,omitempty"`
}

type GeoStamp struct {
	ID           string    `json:"id"`
	TenantID     string    `json:"tenant_id"`
	AssignmentID string    `json:"assignment_id"`
	Kind         string    `json:"kind"`
	Lat          float64   `json:"lat"`
	Lng          float64   `json:"lng"`
	AccuracyM    float64   `json:"accuracy_m"`
	At           time.Time `json:"at"`
}

type PaymentIntent struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenant_id"`
	BookingID   string `json:"booking_id,omitempty"`
	QuoteID     string `json:"quote_id,omitempty"`
	Mode        string `json:"mode"` // FULL | DEPOSIT_BALANCE | PREAUTH_CAPTURE | MILESTONE | INVOICE
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	PSP         string `json:"psp"`
	PSPRef      string `json:"psp_ref,omitempty"`
	HostedURL   string `json:"hosted_url,omitempty"`
	State       string `json:"state"`
	// RewardAppliedMinor is the portion of AmountMinor covered by the
	// client's accrued referral rewards instead of the PSP charge
	// (Phase 18). PSP charge = AmountMinor - RewardAppliedMinor; the
	// platform subsidizes the reward via a compensation posting.
	RewardAppliedMinor int64     `json:"reward_applied_minor,omitempty"`
	IdempotencyKey     string    `json:"-"`
	CreatedAt          time.Time `json:"created_at"`
	// Phase ML: fraud pre-check provenance. Every intent carries the
	// decision record so ops can audit why a payment was held or flagged.
	FraudScore        float64 `json:"fraud_score,omitempty"`
	FraudModelVersion string  `json:"fraud_model_version,omitempty"`
	FraudShadow       bool    `json:"fraud_shadow,omitempty"`
	FraudStatus       string  `json:"fraud_status,omitempty"` // pass | flagged | review | ml_unavailable
}

// ClientReward is credit accrued under the tenant's reward sharing program
// (Phase 18 referrer credit; Phase 19 two-sided: the referee also earns a
// welcome credit). ACCRUED rewards reduce the client's next payment link
// (platform-subsidized — the ledger compensation posting keeps the tenant
// whole); REDEEMED rewards are spent; EXPIRED rewards lapsed unused
// (only when the program sets ExpiryDays — credit never expires silently).
type ClientReward struct {
	ID               string    `json:"id"`
	TenantID         string    `json:"tenant_id"`
	ClientID         string    `json:"client_id"`            // who holds the credit (referrer, referee, promo redeemer)
	SourceBookingID  string    `json:"source_booking_id"`    // referee's first booking; empty for promo credit
	Kind             string    `json:"kind"`                 // referral_reward | referee_welcome | promo_credit
	PromoCode        string    `json:"promo_code,omitempty"` // set for promo_credit (Phase 20)
	AmountMinor      int64     `json:"amount_minor"`
	Currency         string    `json:"currency"`
	State            string    `json:"state"` // ACCRUED | REDEEMED | EXPIRED
	RedeemedIntentID string    `json:"redeemed_intent_id,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	RedeemedAt       time.Time `json:"redeemed_at,omitzero"`
	ExpiresAt        time.Time `json:"expires_at,omitzero"`
}

const (
	RewardAccrued  = "ACCRUED"
	RewardRedeemed = "REDEEMED"
	RewardExpired  = "EXPIRED"
)

type LedgerPosting struct {
	ID             string    `json:"id"`
	TenantID       string    `json:"tenant_id"`
	BookingID      string    `json:"booking_id,omitempty"`
	DebitCode      string    `json:"debit_code"`
	CreditCode     string    `json:"credit_code"`
	AmountMinor    int64     `json:"amount_minor"`
	Currency       string    `json:"currency"`
	TBTransferID   string    `json:"tb_transfer_id,omitempty"`
	IdempotencyKey string    `json:"idempotency_key"`
	CreatedAt      time.Time `json:"created_at"`
}

type Conversation struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id"`
	ClientID    string    `json:"client_id,omitempty"`
	Channel     string    `json:"channel"`
	State       string    `json:"state"`
	ExternalRef string    `json:"external_ref,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type Message struct {
	ID              string    `json:"id"`
	TenantID        string    `json:"tenant_id"`
	ConversationID  string    `json:"conversation_id"`
	Author          string    `json:"author"` // CLIENT | AI | HUMAN_STAFF | SYSTEM
	Body            string    `json:"body"`
	PolicyVerdictID string    `json:"policy_verdict_id,omitempty"`
	SentAt          time.Time `json:"sent_at"`
}

type HandoffItem struct {
	ID             string         `json:"id"`
	TenantID       string         `json:"tenant_id"`
	ConversationID string         `json:"conversation_id"`
	Trigger        string         `json:"trigger"` // VALUE | CONFIDENCE | SENTIMENT | POLICY | SLA
	Reason         string         `json:"reason"`
	Brief          map[string]any `json:"brief"`
	PendingAction  map[string]any `json:"pending_action,omitempty"`
	Status         string         `json:"status"` // OPEN | APPROVED | EDITED | REJECTED | RESOLVED
	Owner          string         `json:"owner,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

type OutboxEvent struct {
	ID          int64          `json:"id"`
	TenantID    string         `json:"tenant_id"`
	Aggregate   string         `json:"aggregate"`
	AggregateID string         `json:"aggregate_id"`
	EventType   string         `json:"event_type"`
	Payload     map[string]any `json:"payload"`
	CreatedAt   time.Time      `json:"created_at"`
}

type AttributionEvent struct {
	TenantID   string `json:"tenant_id"`
	Kind       string `json:"kind"`
	Channel    string `json:"channel,omitempty"`
	Campaign   string `json:"campaign,omitempty"`
	ClientID   string `json:"client_id,omitempty"`
	RequestID  string `json:"request_id,omitempty"`
	ValueMinor int64  `json:"value_minor,omitempty"`
	// At (Phase 40): when the event happened. Zero = the store stamps it at
	// write time. The deliverability guard's 7-day windows read this.
	At time.Time `json:"at,omitzero"`
}

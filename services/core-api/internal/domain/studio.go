package domain

// Phase 30: Site Studio — the design layer for the public acquisition site.
//
// Research verdict (recorded in docs/phase30.md): the open-source builder
// landscape splits into full CMSs (WordPress GPL, Ghost MIT — separate
// stacks, not embeddable), self-hosted builders with copyleft obligations
// (Webstudio/Silex/VvvebJs, AGPL — unusable inside a commercial SaaS), and
// embeddable editor frameworks (GrapesJS BSD-3, Puck MIT). We deliberately
// build the studio as a DATA layer on our own SSR template engine rather
// than embedding a drag-drop canvas: the site's content is already
// data-driven (catalog, areas, i18n, reviews), so "design" = theme tokens
// + generated copy, and Puck (MIT, React) is the evaluated candidate for a
// free-form canvas if tenants outgrow presets.

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// StudioService generates and applies site design + content.
type StudioService struct {
	s      *Services
	assist *CaseAssistClient // concierge-agent; empty base = template fallback
}

func NewStudioService(s *Services, assist *CaseAssistClient) *StudioService {
	return &StudioService{s: s, assist: assist}
}

// StudioPreset is a named, curated theme bundle.
type StudioPreset struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Primary     string `json:"primary"`
	Accent      string `json:"accent"`
	Font        string `json:"font"`
	Corners     string `json:"corners"`
}

// studioPresets is the curated gallery. "noir-gold" is the Phase 29
// default look, so existing tenants render identically until they pick
// another preset.
var studioPresets = []StudioPreset{
	{"noir-gold", "Luxury default — dark navy hero, gold accents, serif display.", "#0e1626", "#c9a227", "serif", "rounded"},
	{"azure-modern", "Contemporary — deep blue hero, bright blue accents, clean sans.", "#0b2447", "#19a7ce", "sans", "rounded"},
	{"slate-minimal", "Minimal — near-black on white, restrained slate, sans.", "#111827", "#374151", "sans", "sharp"},
	{"emerald-classic", "Classic heritage — deep green, warm gold, serif.", "#10281f", "#b98a2f", "serif", "rounded"},
	{"terracotta-warm", "Warm hospitality — burnt umber hero, terracotta accents, serif.", "#3b1f16", "#c96f4a", "serif", "rounded"},
}

func StudioPresets() []StudioPreset { return studioPresets }

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// ValidateTheme normalizes and validates a theme. Unknown preset names,
// malformed colors and unknown enum values are rejected (ErrValidation) —
// the site must never render broken CSS from stored state.
func ValidateTheme(t *model.SiteTheme) error {
	if t == nil {
		return nil
	}
	preset := strings.ToLower(strings.TrimSpace(t.Preset))
	if preset != "" && preset != "custom" {
		found := false
		for _, p := range studioPresets {
			if p.Name == preset {
				found = true
				break
			}
		}
		// Phase 75: v2 art-direction packages are also valid presets.
		if !found {
			for _, p := range studioPacks {
				if p.Name == preset {
					found = true
					break
				}
			}
		}
		if !found {
			return httpx.ErrValidation
		}
	}
	t.Preset = preset
	for _, c := range []string{t.Primary, t.Accent} {
		if c != "" && !hexColor.MatchString(c) {
			return httpx.ErrValidation
		}
	}
	t.Primary, t.Accent = strings.ToLower(t.Primary), strings.ToLower(t.Accent)
	if t.Font != "" && t.Font != "serif" && t.Font != "sans" {
		return httpx.ErrValidation
	}
	if t.Corners != "" && t.Corners != "rounded" && t.Corners != "sharp" {
		return httpx.ErrValidation
	}
	return nil
}

// SiteDesigns enumerates the landing LAYOUT families the site engine can
// render (Phase 32). Empty = classic.
var SiteDesigns = map[string]bool{"": true, "classic": true, "editorial": true}

// SiteSections enumerates the landing sections a tenant may hide via
// site_config.hidden_sections (Phase 32). Visibility only — ordering stays
// engine-owned so the conversion narrative can't be scrambled.
var SiteSections = map[string]bool{
	"trust": true, "stats": true, "services": true, "steps": true,
	"platform": true, "gallery": true, "reviews": true, "areas": true, "cta": true,
	// Phase 75 sections.
	"fleet": true, "story": true, "trustedby": true, "faq": true,
}

// MaxGalleryImages caps the landing gallery strip (Phase 32).
const MaxGalleryImages = 8

// SiteContentBlocks (Phase 54): the closed vocabulary of marketer-editable
// copy slots — Mautic "content blocks" borrowed onto the SSR engine.
// Curated slots, never freeform HTML: the page structure stays
// engine-owned (the Phase 32 curated-beats-freeform rule).
var SiteContentBlocks = map[string]bool{
	"hero_tagline": true, // hero paragraph — display only, meta/OG stay engine-derived
	"cta_label":    true, // primary landing CTA button
	"footer_note":  true, // footer tagline line
	"announcement": true, // slim top bar; empty = not rendered at all
	// Phase 75: the editorial story block (studio-generated or
	// marketer-written).
	"story_title": true, // story section headline
	"story_body":  true, // story section prose (longer cap)
}

// MaxContentBlockLen keeps a block a headline, not a page (280 chars).
const MaxContentBlockLen = 280

// contentBlockCaps: per-slot rune caps (Phase 75 adds one prose slot;
// everything else stays headline-length).
var contentBlockCaps = map[string]int{"story_body": 1200}

func contentBlockCap(key string) int {
	if c, ok := contentBlockCaps[key]; ok {
		return c
	}
	return MaxContentBlockLen
}

// Pack limits (Phase 55): a pack is a curated bundle, not a catalog dump.
const (
	MaxPacks          = 12
	MaxPackServices   = 12
	MaxPackPitchRunes = 600
)

var packSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,59}$`)

// ValidatePacks enforces the Phase 55 pack contract on every site_config
// write: slug grammar + uniqueness, name present, service count cap,
// per-locale plain-text pitch. Service ids are NOT existence-checked here
// — catalog rows can be deleted later, so membership resolves at render
// (dangling ids drop out; an empty pack has no page).
func ValidatePacks(packs []model.IndustryPack) error {
	if len(packs) > MaxPacks {
		return httpx.ErrValidation
	}
	seen := map[string]bool{}
	for _, pk := range packs {
		if !packSlug.MatchString(pk.Slug) || strings.TrimSpace(pk.Name) == "" {
			return httpx.ErrValidation
		}
		if seen[pk.Slug] {
			return httpx.ErrValidation
		}
		seen[pk.Slug] = true
		if len(pk.ServiceIDs) == 0 || len(pk.ServiceIDs) > MaxPackServices {
			return httpx.ErrValidation
		}
		for loc, text := range pk.Pitch {
			if !blockLocale.MatchString(loc) {
				return httpx.ErrValidation
			}
			if len([]rune(text)) > MaxPackPitchRunes || strings.ContainsAny(text, "<>") {
				return httpx.ErrValidation
			}
		}
		if len(pk.PromoID) > 80 {
			return httpx.ErrValidation
		}
	}
	return nil
}

var blockLocale = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)

// ValidateContentBlocks enforces the Phase 54 contract: known slots,
// well-formed locale keys, plain text (no markup — the template would
// escape it anyway, and silent literal `<b>` output would confuse
// marketers), length cap, and empty values dropped (clearing a block
// restores the engine copy).
func ValidateContentBlocks(blocks map[string]map[string]string) (map[string]map[string]string, error) {
	if len(blocks) == 0 {
		return nil, nil
	}
	out := map[string]map[string]string{}
	for key, perLocale := range blocks {
		if !SiteContentBlocks[key] {
			return nil, httpx.ErrValidation
		}
		for loc, text := range perLocale {
			if !blockLocale.MatchString(loc) {
				return nil, httpx.ErrValidation
			}
			text = strings.TrimSpace(text)
			if text == "" {
				continue
			}
			if len([]rune(text)) > contentBlockCap(key) || strings.ContainsAny(text, "<>") {
				return nil, httpx.ErrValidation
			}
			if out[key] == nil {
				out[key] = map[string]string{}
			}
			out[key][loc] = text
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// ValidateSiteConfig (Phase 32) validates every design-bearing site_config
// field on EVERY write path. PUT /v1/tenant patches site_config wholesale
// and used to bypass ValidateTheme entirely — an invalid preset posted
// there would have rendered broken CSS until someone noticed.
func ValidateSiteConfig(sc *model.SiteConfig) error {
	if sc == nil {
		return nil
	}
	if err := ValidateTheme(sc.Theme); err != nil {
		return err
	}
	design := strings.ToLower(strings.TrimSpace(sc.Design))
	if !SiteDesigns[design] {
		return httpx.ErrValidation
	}
	sc.Design = design
	seen := map[string]bool{}
	keep := sc.HiddenSections[:0]
	for _, s := range sc.HiddenSections {
		s = strings.ToLower(strings.TrimSpace(s))
		if !SiteSections[s] {
			return httpx.ErrValidation
		}
		if !seen[s] {
			seen[s] = true
			keep = append(keep, s)
		}
	}
	sc.HiddenSections = keep
	if len(sc.GalleryIDs) > MaxGalleryImages {
		return httpx.ErrValidation
	}
	// Phase 54: marketer content blocks — validated on every write path.
	blocks, err := ValidateContentBlocks(sc.ContentBlocks)
	if err != nil {
		return err
	}
	sc.ContentBlocks = blocks
	// Phase 55: industry packs.
	if err := ValidatePacks(sc.Packs); err != nil {
		return err
	}
	// Phase 75: art-direction tokens + new site sections.
	if err := ValidateThemeV2(sc.Theme); err != nil {
		return err
	}
	if err := ValidateSiteV2(sc); err != nil {
		return err
	}
	return nil
}

// ResolveTheme returns the effective token set: preset bundle overlaid
// with explicit token overrides. Nil theme = the default (noir-gold).
func ResolveTheme(t *model.SiteTheme) StudioPreset {
	base := studioPresets[0]
	if t != nil {
		for _, p := range studioPresets {
			if p.Name == t.Preset {
				base = p
				break
			}
		}
		if t.Primary != "" {
			base.Primary = t.Primary
		}
		if t.Accent != "" {
			base.Accent = t.Accent
		}
		if t.Font != "" {
			base.Font = t.Font
		}
		if t.Corners != "" {
			base.Corners = t.Corners
		}
	}
	return base
}

// SetTheme validates and persists a theme inside site_config, preserving
// every other site_config field.
func (svc *StudioService) SetTheme(ctx context.Context, tenantID string, theme *model.SiteTheme) (*model.SiteTheme, error) {
	if err := ValidateTheme(theme); err != nil {
		return nil, err
	}
	if err := ValidateThemeV2(theme); err != nil {
		return nil, err
	}
	t, err := svc.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	t.SiteConfig.Theme = theme
	if _, err := svc.s.Tenants.UpdateConfig(ctx, t); err != nil {
		return nil, err
	}
	svc.s.Events.Emit(ctx, tenantID, "tenant", tenantID, "site.theme_updated", map[string]any{"preset": theme.Preset})
	return theme, nil
}

// ---------------------------------------------------------- content generation

// StudioDraft is the business-case → content pack. Always a DRAFT: nothing
// is written until ApplyDraft. Provenance is labeled — "agent:*" when the
// concierge-agent produced it, "template" for the deterministic fallback.
type StudioDraft struct {
	Locale       string            `json:"locale"`
	Tagline      string            `json:"tagline"`
	Description  string            `json:"description"`
	ServiceDescs map[string]string `json:"service_descs"` // catalog service ID → description
	Engine       string            `json:"engine"`        // provenance, never hidden
	// Phase 75: full-page generation. Story feeds the editorial story
	// block (content blocks story_title/story_body for the draft
	// locale); FAQs feed the landing FAQ section + FAQPage JSON-LD.
	// FAQs are derived from REAL tenant facts (rails, areas, catalog)
	// even on the agent path — marketing prose may be drafted, facts
	// may not be invented.
	StoryTitle string          `json:"story_title,omitempty"`
	StoryBody  string          `json:"story_body,omitempty"`
	FAQs       []model.SiteFAQ `json:"faqs,omitempty"`
}

// GenerateContent drafts tagline/description/per-service copy from a free-
// text business case plus the tenant's REAL catalog (names, prices, areas —
// the generator never invents services). With the concierge-agent
// configured, the agent writes the copy (intent "site-content"); any agent
// failure or empty base falls back to deterministic template prose. Either
// way the engine is labeled on the draft.
func (svc *StudioService) GenerateContent(ctx context.Context, tenantID, businessCase, locale string) (*StudioDraft, error) {
	t, err := svc.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if locale == "" {
		locales := t.SiteConfig.Locales
		if len(locales) > 0 {
			locale = locales[0]
		} else {
			locale = "en"
		}
	}
	services, err := svc.s.Store.Catalog().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	areas, err := svc.s.Store.Geo().Areas(ctx, tenantID)
	if err != nil {
		return nil, err
	}

	// Agent path: one Draft call per artifact, intent "site-content". All
	// context the agent sees is real tenant data + the operator's business
	// case; outputs remain drafts pending explicit apply.
	if svc.assist != nil {
		draft := &StudioDraft{Locale: locale, ServiceDescs: map[string]string{}, Engine: "template"}
		var sb strings.Builder
		fmt.Fprintf(&sb, "Business case: %s\nTenant: %s\nServices: ", businessCase, t.Name)
		for _, s2 := range services {
			fmt.Fprintf(&sb, "%s (%s); ", s2.Name, s2.Vertical)
		}
		fmt.Fprintf(&sb, "\nAreas: ")
		for _, a := range areas {
			fmt.Fprintf(&sb, "%s; ", a.Name)
		}
		ctxStr := sb.String()
		// Every piece is its own agent call; they run four at a time (the
		// model server's parallel slots), so a large catalog still drafts
		// well inside the gateway's 100 s limit.
		type job struct {
			intent, ctx string
			set         func(text, engine string)
		}
		var mu sync.Mutex
		var tagEngine string
		jobs := []job{
			{"site-content tagline " + locale, ctxStr, func(t, e string) { draft.Tagline, tagEngine = t, e }},
			{"site-content description " + locale, ctxStr, func(t, _ string) { draft.Description = t }},
			{"site-content story-title " + locale, ctxStr, func(t, _ string) { draft.StoryTitle = t }},
			{"site-content story-body " + locale, ctxStr, func(t, _ string) { draft.StoryBody = t }},
		}
		for _, s2 := range services {
			if !s2.Active {
				continue
			}
			id := s2.ID
			jobs = append(jobs, job{"site-content service-description " + locale,
				fmt.Sprintf("%s\nService: %s (%s, %s %.2f)", ctxStr, s2.Name, s2.Vertical, s2.Currency, float64(s2.BaseMinor)/100),
				func(t, _ string) { draft.ServiceDescs[id] = t }})
		}
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for _, j := range jobs {
			wg.Add(1)
			go func(j job) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				text, engine, err := svc.assist.Draft(ctx, j.intent, j.ctx)
				if err != nil || strings.TrimSpace(text) == "" {
					return
				}
				mu.Lock()
				j.set(strings.TrimSpace(text), engine)
				mu.Unlock()
			}(j)
		}
		wg.Wait()
		ok := draft.Tagline != "" && draft.Description != ""
		if ok {
			draft.Engine = tagEngine
		}
		if ok && draft.Tagline != "" && draft.Description != "" {
			draft.FAQs = generateFAQs(t, services, areas, svc.s.Payments.LiveRails(t.PaymentConfig))
			return draft, nil
		}
		// partial failure → full deterministic fallback (never ship a
		// half-agent/half-template draft — provenance would lie)
	}

	// Deterministic fallback: template prose from real data only.
	draft := &StudioDraft{Locale: locale, ServiceDescs: map[string]string{}, Engine: "template"}
	areaNames := make([]string, 0, len(areas))
	for _, a := range areas {
		areaNames = append(areaNames, a.Name)
	}
	switch {
	case strings.HasPrefix(locale, "pt"):
		draft.Tagline = fmt.Sprintf("%s — serviço premium, organizado de ponta a ponta.", t.Name)
		draft.Description = taglineOrCase(businessCase, t.Name)
	default:
		draft.Tagline = fmt.Sprintf("%s — premium service, arranged end to end.", t.Name)
		draft.Description = taglineOrCase(businessCase, t.Name)
	}
	for _, s2 := range services {
		if !s2.Active {
			continue
		}
		d := s2.Name + " — " + humanizeVertical(s2.Vertical) + " by " + t.Name
		if s2.BaseMinor > 0 {
			d += fmt.Sprintf(", from %s %.2f", s2.Currency, float64(s2.BaseMinor)/100)
		}
		draft.ServiceDescs[s2.ID] = d + "."
	}
	// Phase 75 fallback: story + FAQs from real tenant facts.
	draft.StoryTitle, draft.StoryBody = generateStory(t, businessCase, areas, locale)
	draft.FAQs = generateFAQs(t, services, areas, svc.s.Payments.LiveRails(t.PaymentConfig))
	return draft, nil
}

// generateStory builds the editorial story block from real data: the
// operator's business case (or a fact-only default), the tenant name and
// the configured coverage. Never invents facts.
func generateStory(t *model.Tenant, businessCase string, areas []model.ServiceArea, locale string) (string, string) {
	names := make([]string, 0, len(areas))
	for _, a := range areas {
		names = append(names, a.Name)
	}
	title := t.Name
	body := strings.TrimSpace(businessCase)
	if body == "" {
		body = fmt.Sprintf("%s operates a chauffeured concierge service", t.Name)
		if len(names) > 0 {
			body += " across " + strings.Join(names, ", ")
		}
		body += ". Every booking is confirmed by a dedicated concierge with live tracking and a full receipt trail."
	}
	if len([]rune(body)) > 1100 {
		body = string([]rune(body)[:1100])
	}
	return title, body
}

// generateFAQs derives landing Q&A from facts the platform already
// knows: payment rails actually live, the real coverage list, the real
// booking channels. A fact the platform doesn't hold is never asserted.
func generateFAQs(t *model.Tenant, services []model.CatalogService, areas []model.ServiceArea, liveRails []string) []model.SiteFAQ {
	var faqs []model.SiteFAQ
	if len(areas) > 0 {
		names := make([]string, 0, len(areas))
		for _, a := range areas {
			names = append(names, a.Name)
		}
		faqs = append(faqs, model.SiteFAQ{
			Q: "Where does " + t.Name + " operate?",
			A: "We currently serve " + strings.Join(names, ", ") + ". Each area page lists the services available there.",
		})
	}
	if len(liveRails) > 0 {
		faqs = append(faqs, model.SiteFAQ{
			Q: "How do I pay for my booking?",
			A: "Your concierge sends one secure payment link per booking. Payment is processed online and the receipt stays in your booking thread.",
		})
	}
	faqs = append(faqs, model.SiteFAQ{
		Q: "How do I book?",
		A: "Book online through the instant booking form, or message us on WhatsApp — a dedicated concierge confirms every detail before anything is booked.",
	})
	if len(services) > 0 {
		faqs = append(faqs, model.SiteFAQ{
			Q: "What services are available?",
			A: fmt.Sprintf("The catalog lists %d services with transparent starting prices on each service page.", len(services)),
		})
	}
	return faqs
}

// LiveFAQs keeps the generated answers of saved FAQs current: an answer the platform wrote from facts (the
// areas served, how many services) is written again from today's facts when the page is shown, so it never
// lists areas since removed or an old service count (manual bug #19). FAQs the business wrote stay as written.
func LiveFAQs(t *model.Tenant, saved []model.SiteFAQ, services []model.CatalogService, areas []model.ServiceArea, liveRails []string) []model.SiteFAQ {
	fresh := map[string]string{}
	for _, f := range generateFAQs(t, services, areas, liveRails) {
		fresh[f.Q] = f.A
	}
	out := make([]model.SiteFAQ, 0, len(saved))
	for _, f := range saved {
		switch {
		case f.Q == "Where does "+t.Name+" operate?" && strings.HasPrefix(f.A, "We currently serve "):
			a, ok := fresh[f.Q]
			if !ok {
				continue // no areas any more: the question is dropped, not answered with old ones
			}
			f.A = a
		case f.Q == "What services are available?" && strings.HasPrefix(f.A, "The catalog lists "):
			a, ok := fresh[f.Q]
			if !ok {
				continue
			}
			f.A = a
		}
		out = append(out, f)
	}
	return out
}

// defaultStudioLocale mirrors the locale defaulting in GenerateContent:
// first configured locale, else "en".
func defaultStudioLocale(t *model.Tenant) string {
	if len(t.SiteConfig.Locales) > 0 {
		return t.SiteConfig.Locales[0]
	}
	return "en"
}

func taglineOrCase(businessCase, name string) string {
	bc := strings.TrimSpace(businessCase)
	if bc == "" {
		return fmt.Sprintf("%s — every booking includes a dedicated concierge, live tracking and WhatsApp confirmation.", name)
	}
	if len(bc) > 300 {
		bc = bc[:300]
	}
	return bc
}

func humanizeVertical(v string) string {
	return strings.ToLower(strings.ReplaceAll(v, "_", " "))
}

// ApplyDraft writes a draft into brand_i18n (tagline/description for the
// locale) and catalog desc_i18n overrides. Validates every service ID
// belongs to the tenant before writing anything (all-or-nothing).
func (svc *StudioService) ApplyDraft(ctx context.Context, tenantID string, d *StudioDraft) error {
	if d == nil || (d.Tagline == "" && d.Description == "" && len(d.ServiceDescs) == 0 &&
		d.StoryTitle == "" && d.StoryBody == "" && len(d.FAQs) == 0) {
		return httpx.ErrValidation
	}
	t, err := svc.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return err
	}
	services, err := svc.s.Store.Catalog().List(ctx, tenantID)
	if err != nil {
		return err
	}
	byID := map[string]*model.CatalogService{}
	for i := range services {
		byID[services[i].ID] = &services[i]
	}
	for id := range d.ServiceDescs {
		if _, ok := byID[id]; !ok {
			return httpx.ErrValidation // foreign service ID — refuse wholesale
		}
	}
	if d.Tagline != "" || d.Description != "" {
		if t.SiteConfig.BrandI18n == nil {
			t.SiteConfig.BrandI18n = map[string]map[string]string{}
		}
		m := t.SiteConfig.BrandI18n[d.Locale]
		if m == nil {
			m = map[string]string{}
		}
		if d.Tagline != "" {
			m["tagline"] = d.Tagline
		}
		if d.Description != "" {
			m["description"] = d.Description
		}
		t.SiteConfig.BrandI18n[d.Locale] = m
		if _, err := svc.s.Tenants.UpdateConfig(ctx, t); err != nil {
			return err
		}
	}
	// Phase 75: story block (per-locale content blocks) + landing FAQs.
	// FAQs are site-wide (one section, one JSON-LD graph), so they apply
	// only from the default-locale draft — a secondary-locale draft
	// would otherwise overwrite the section with the wrong language.
	if d.StoryTitle != "" || d.StoryBody != "" || len(d.FAQs) > 0 {
		if d.StoryTitle != "" || d.StoryBody != "" {
			if t.SiteConfig.ContentBlocks == nil {
				t.SiteConfig.ContentBlocks = map[string]map[string]string{}
			}
			if d.StoryTitle != "" {
				t.SiteConfig.ContentBlocks["story_title"] = map[string]string{d.Locale: d.StoryTitle}
			}
			if d.StoryBody != "" {
				t.SiteConfig.ContentBlocks["story_body"] = map[string]string{d.Locale: d.StoryBody}
			}
		}
		if len(d.FAQs) > 0 && d.Locale == defaultStudioLocale(t) {
			t.SiteConfig.FAQs = d.FAQs
		}
		if err := ValidateSiteConfig(&t.SiteConfig); err != nil {
			return err // the draft itself was invalid — refuse wholesale
		}
		if _, err := svc.s.Tenants.UpdateConfig(ctx, t); err != nil {
			return err
		}
	}
	for id, desc := range d.ServiceDescs {
		svcRow := byID[id]
		if svcRow.DescI18n == nil {
			svcRow.DescI18n = map[string]string{}
		}
		svcRow.DescI18n[d.Locale] = desc
		if err := svc.s.Store.Catalog().Update(ctx, svcRow); err != nil {
			return err
		}
	}
	svc.s.Events.Emit(ctx, tenantID, "tenant", tenantID, "site.content_applied",
		map[string]any{"locale": d.Locale, "engine": d.Engine, "services": len(d.ServiceDescs)})
	return nil
}

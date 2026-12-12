package server_test

// Phase 75 quality gates: the v3 template, art-direction packages, hero
// variants, stock fallback, fleet showcase, marquee, FAQs + JSON-LD,
// motion levels — plus the static performance budget that keeps the
// server-rendered speed edge over client-side competitors.

import (
	"net/http"
	"strings"
	"testing"
)

func landingBody(t *testing.T, env *testEnv) string {
	t.Helper()
	code, _, body := getHost(t, env.server.URL, "/site/taylor/", "", "", "")
	if code != http.StatusOK {
		t.Fatalf("landing: got %d", code)
	}
	return body
}

func TestV3TemplateBaselines75(t *testing.T) {
	env := newEnv(t)
	seedLisbonTenant(t, env)
	body := landingBody(t, env)
	for _, want := range []string{
		`class="design-classic hero-fullbleed motion-`,
		"--ink:", "--on-accent:", "--hairline:", "--font-body:", // full token set
		"fonts.googleapis.com/css2", // curated type pairing
		"display=swap",
		"images.unsplash.com", // stock hero fallback (no tenant media)
		"fetchpriority=\"high\"",
		"srcset=",                // responsive candidates
		"data-reveal",            // scroll-reveal hooks
		"prefers-reduced-motion", // a11y gate
		"IntersectionObserver",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("v3 landing missing %q", want)
		}
	}
}

func TestHeroVariants75(t *testing.T) {
	env := newEnv(t)
	seedLisbonTenant(t, env)

	// typographic: no hero image at all, oversized display.
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"site_config": map[string]any{"hero_variant": "typographic"},
	}, http.StatusOK, nil)
	body := landingBody(t, env)
	if !strings.Contains(body, "hero-typographic") {
		t.Fatal("typographic variant class missing")
	}
	if strings.Contains(body, `class="hero-bg"`) {
		t.Fatal("typographic hero must render no imagery")
	}
	if strings.Contains(body, "images.unsplash.com/photo-1513635269975") {
		t.Fatal("typographic hero must not pull stock")
	}

	// split: media panel beside the copy.
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"site_config": map[string]any{"hero_variant": "split"},
	}, http.StatusOK, nil)
	if body := landingBody(t, env); !strings.Contains(body, `class="hero-media"`) {
		t.Fatal("split variant media panel missing")
	}

	// video: http URLs are refused on the write path (a mixed-content
	// hero is a broken hero); https renders <video> with poster fallback.
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"site_config": map[string]any{"hero_variant": "video",
			"hero_video_url": "http://insecure.example/hero.mp4"},
	}, http.StatusUnprocessableEntity, nil)
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"site_config": map[string]any{"hero_variant": "video",
			"hero_video_url": "https://cdn.example/hero.mp4"},
	}, http.StatusOK, nil)
	body = landingBody(t, env)
	for _, want := range []string{"<video class=\"hero-bg\"", "muted loop playsinline", "hero.mp4"} {
		if !strings.Contains(body, want) {
			t.Fatalf("video hero missing %q", want)
		}
	}

	// bogus variant refused on the write path.
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"site_config": map[string]any{"hero_variant": "parallax-explosion"},
	}, http.StatusUnprocessableEntity, nil)
}

func TestFleetShowcaseAndMarquee75(t *testing.T) {
	env := newEnv(t)
	seedLisbonTenant(t, env)
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"site_config": map[string]any{
			"fleet": []map[string]any{
				{"name": "Mercedes S-Class", "class": "sedan", "blurb": "Executive sedan, rear privacy glass."},
				{"name": "Range Rover", "class": "suv"},
				{"name": "Mercedes V-Class", "class": "van", "stock_slot": "fleet-van"},
			},
			"trusted_by": []string{"Hotel Avenida", "Altis Group", "SL Benfica"},
		},
	}, http.StatusOK, nil)
	body := landingBody(t, env)
	for _, want := range []string{
		"The fleet", "Mercedes S-Class", "Range Rover", "Mercedes V-Class",
		"fl-class", "fl-blurb", "images.unsplash.com", // stock fleet slots
		"marquee-inner", "Hotel Avenida", "SL Benfica",
		`aria-label="Trusted by"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("fleet/marquee missing %q", want)
		}
	}
	// Marquee duplicates the list for the seamless loop.
	if strings.Count(body, "Hotel Avenida") != 2 {
		t.Fatal("marquee must render the list twice (aria-hidden duplicate)")
	}
	// Hidden-section gate applies to the new sections.
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"site_config": map[string]any{"hidden_sections": []string{"fleet", "trustedby"}},
	}, http.StatusOK, nil)
	body = landingBody(t, env)
	if strings.Contains(body, "Mercedes S-Class") || strings.Contains(body, `<div class="marquee"`) {
		t.Fatal("hidden_sections must gate fleet and trustedby")
	}
}

func TestLandingFAQsAndJSONLD75(t *testing.T) {
	env := newEnv(t)
	seedLisbonTenant(t, env)
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"site_config": map[string]any{
			"faqs": []map[string]string{
				{"q": "Do you serve Cascais?", "a": "Yes — Cascais is inside our Lisbon coverage."},
				{"q": "Can I pay by card?", "a": "Your concierge sends a secure payment link."},
			},
		},
	}, http.StatusOK, nil)
	body := landingBody(t, env)
	for _, want := range []string{
		"Do you serve Cascais?", "secure payment link",
		`"@type":"FAQPage"`, "faq", // section + structured data
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("FAQ landing missing %q", want)
		}
	}
	// Validation: markup and oversized entries refused on write.
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"site_config": map[string]any{
			"faqs": []map[string]string{{"q": "<b>bad</b>", "a": "x"}},
		},
	}, http.StatusUnprocessableEntity, nil)
}

func TestStudioDraftV2RoundTrip75(t *testing.T) {
	env := newEnv(t)
	seedLisbonTenant(t, env)
	var draft struct {
		Locale     string `json:"locale"`
		Tagline    string `json:"tagline"`
		StoryTitle string `json:"story_title"`
		StoryBody  string `json:"story_body"`
		FAQs       []struct {
			Q string `json:"q"`
			A string `json:"a"`
		} `json:"faqs"`
		Engine string `json:"engine"`
	}
	env.do("POST", "/v1/studio/generate", env.tenantID, map[string]any{
		"business_case": "Chauffeured airport transfers and private tours for five-star hotels in Lisbon.",
		"locale":        "pt-PT", // the default locale — FAQs apply site-wide only from it
	}, http.StatusOK, &draft)
	if draft.Tagline == "" || draft.StoryTitle == "" || draft.StoryBody == "" {
		t.Fatalf("v2 draft incomplete: %+v", draft)
	}
	if len(draft.FAQs) == 0 {
		t.Fatal("v2 draft must include fact-derived FAQs")
	}
	if !strings.Contains(strings.Join(func() []string {
		var qs []string
		for _, f := range draft.FAQs {
			qs = append(qs, f.A)
		}
		return qs
	}(), " "), "Lisbon") {
		t.Fatal("FAQs must be derived from real coverage (Lisbon)")
	}
	// Apply: story lands in content blocks, FAQs in site_config — and
	// the landing renders them.
	env.do("POST", "/v1/studio/apply", env.tenantID, draft, http.StatusOK, nil)
	body := landingBody(t, env)
	if !strings.Contains(body, "story") || !strings.Contains(body, "st-b") {
		t.Fatal("applied story block not rendered")
	}
	for _, f := range draft.FAQs {
		if !strings.Contains(body, f.Q) {
			t.Fatalf("applied FAQ %q not rendered", f.Q)
		}
	}
}

func TestMotionLevels75(t *testing.T) {
	env := newEnv(t)
	seedLisbonTenant(t, env)
	// Default pack = full motion: script present.
	if body := landingBody(t, env); !strings.Contains(body, "IntersectionObserver") {
		t.Fatal("full motion must ship the reveal script")
	}
	// motion:none — no script, no reveal classes applied by JS.
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"site_config": map[string]any{"theme": map[string]any{"preset": "custom", "motion": "none"}},
	}, http.StatusOK, nil)
	body := landingBody(t, env)
	if strings.Contains(body, "IntersectionObserver") {
		t.Fatal("motion:none must not ship the reveal script")
	}
	if !strings.Contains(body, "motion-none") {
		t.Fatal("body class must carry motion-none")
	}
	// bogus motion level refused.
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"site_config": map[string]any{"theme": map[string]any{"preset": "custom", "motion": "seizure"}},
	}, http.StatusUnprocessableEntity, nil)
}

func TestStockOptOut75(t *testing.T) {
	env := newEnv(t)
	seedLisbonTenant(t, env)
	env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
		"site_config": map[string]any{"stock_opt_out": true},
	}, http.StatusOK, nil)
	body := landingBody(t, env)
	if strings.Contains(body, "images.unsplash.com") {
		t.Fatal("stock_opt_out must remove every curated-library URL")
	}
}

func TestPerfBudget75(t *testing.T) {
	env := newEnv(t)
	seedLisbonTenant(t, env)
	body := landingBody(t, env)
	// The speed edge is a feature — guard it.
	if len(body) > 96*1024 {
		t.Fatalf("landing HTML %d bytes exceeds the 96KB budget", len(body))
	}
	if strings.Contains(body, "<script src=") {
		t.Fatal("no external scripts allowed — render-blocking JS is the competitor's disease")
	}
	if strings.Count(body, "rel=\"stylesheet\"") > 1 {
		t.Fatal("at most one stylesheet link (the font pairing)")
	}
	// Every non-hero image lazy-loads; the hero is fetchpriority=high.
	if strings.Contains(body, `<img src="https://images.unsplash.com`) &&
		!strings.Contains(body, `loading="lazy"`) {
		t.Fatal("imagery must lazy-load below the fold")
	}
}

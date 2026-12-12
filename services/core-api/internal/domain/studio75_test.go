package domain

// Phase 75 domain gates: art-direction packages, token resolution
// (packs, legacy presets, overrides), stock library determinism +
// market matching, and write-path validation.

import (
	"strings"
	"testing"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func TestPacksResolveFully75(t *testing.T) {
	packs := StudioPacks()
	if len(packs) != 4 {
		t.Fatalf("want 4 art-direction packages, got %d", len(packs))
	}
	for _, p := range packs {
		r := p.Resolved
		for name, v := range map[string]string{
			"ink": r.Ink, "ink_muted": r.InkMuted, "accent": r.Accent,
			"on_accent": r.OnAccent, "surface": r.Surface,
			"surface_raised": r.SurfaceRaised, "hairline": r.Hairline,
			"radius": r.Radius, "font_display": r.FontDisplay,
			"font_body": r.FontBody, "motion": r.Motion,
		} {
			if v == "" {
				t.Fatalf("pack %s leaves token %s empty — the template must never branch on empties", p.Name, name)
			}
		}
	}
}

func TestResolveThemeV275(t *testing.T) {
	// Nil theme = the new default pack (noir-royale).
	if r := ResolveThemeV2(nil); r.Name != "noir-royale" {
		t.Fatalf("nil theme must default to noir-royale, got %s", r.Name)
	}
	// Legacy presets keep their identity through the token lift.
	r := ResolveThemeV2(&model.SiteTheme{Preset: "azure-modern"})
	if r.Name != "azure-modern" || r.Ink != "#0b2447" {
		t.Fatalf("legacy preset broken: %+v", r)
	}
	if r.FontsURL != "" {
		t.Fatal("legacy presets keep system font stacks (zero network dependency)")
	}
	// Single-token override on top of a pack.
	r = ResolveThemeV2(&model.SiteTheme{Preset: "ivory-brass", Accent: "#FF0000", Motion: "none"})
	if r.Accent != "#FF0000" || r.Motion != "none" || r.Name != "ivory-brass" {
		t.Fatalf("override failed: %+v", r)
	}
	// Unknown preset falls back to the default pack (validation refuses
	// it on write paths; render must still be safe for legacy rows).
	if r := ResolveThemeV2(&model.SiteTheme{Preset: "does-not-exist"}); r.Name != "noir-royale" {
		t.Fatalf("unknown preset must render the default pack, got %s", r.Name)
	}
}

func TestValidateThemeV275(t *testing.T) {
	// v2 pack names are valid presets.
	if err := ValidateTheme(&model.SiteTheme{Preset: "lagos-modern"}); err != nil {
		t.Fatalf("v2 pack must pass legacy validation: %v", err)
	}
	cases := []struct {
		name  string
		theme *model.SiteTheme
		ok    bool
	}{
		{"good tokens", &model.SiteTheme{Preset: "custom", Surface: "#faf8f4", Motion: "subtle"}, true},
		{"bad hex", &model.SiteTheme{Preset: "custom", Hairline: "red"}, false},
		{"bad motion", &model.SiteTheme{Motion: "wild"}, false},
		{"unknown pack", &model.SiteTheme{Preset: "nope"}, false},
	}
	for _, c := range cases {
		err := ValidateTheme(c.theme)
		if err == nil {
			err = ValidateThemeV2(c.theme)
		}
		if c.ok != (err == nil) {
			t.Errorf("%s: ok=%v err=%v", c.name, c.ok, err)
		}
	}
}

func TestStockLibrary75(t *testing.T) {
	// Determinism: same tenant, same slot → same URL.
	a := StockURL("hero", "PT", "tenant-1", 1600)
	b := StockURL("hero", "PT", "tenant-1", 1600)
	if a == "" || a != b {
		t.Fatalf("stock pick not deterministic: %q vs %q", a, b)
	}
	// Market matching: a PT tenant gets Lisbon photography, NG gets Lagos.
	if !strings.Contains(a, "images.unsplash.com") {
		t.Fatalf("not a CDN URL: %q", a)
	}
	ptIDs := map[string]bool{"photo-1513635269975-59663e0ac1ad": true, "photo-1555881400-74d7acaacd8b": true}
	matched := false
	for id := range ptIDs {
		if strings.Contains(a, id) {
			matched = true
		}
	}
	if !matched {
		t.Fatalf("PT tenant should get PT photography, got %q", a)
	}
	// Unknown slot and empty country degrade honestly.
	if u := StockURL("no-such-slot", "PT", "t", 1600); u != "" {
		t.Fatalf("unknown slot must return empty, got %q", u)
	}
	if u := StockURL("fleet-sedan", "", "t", 800); u == "" {
		t.Fatal("universal slots must resolve without a market")
	}
	// Srcset carries three width candidates.
	if got := strings.Count(StockSrcset("hero", "NG", "t"), "images.unsplash.com"); got != 3 {
		t.Fatalf("srcset wants 3 candidates, got %d", got)
	}
	// Every slot referenced by FleetClasses exists in the library.
	for class := range FleetClasses {
		if class == "" {
			continue
		}
		if !StockSlots()["fleet-"+class] {
			t.Errorf("fleet class %s has no stock slot", class)
		}
	}
}

func TestValidateSiteV275(t *testing.T) {
	good := &model.SiteConfig{
		HeroVariant:  "split",
		HeroVideoURL: "https://cdn.example/hero.mp4",
		Fleet: []model.FleetEntry{
			{Name: "S-Class", Class: "sedan"},
			{Name: "V-Class", Class: "van", StockSlot: "fleet-van"},
		},
		TrustedBy: []string{"Hotel Avenida"},
		FAQs:      []model.SiteFAQ{{Q: "Where?", A: "Lisbon and Cascais."}},
	}
	if err := ValidateSiteConfig(good); err != nil {
		t.Fatalf("good config refused: %v", err)
	}
	bad := []*model.SiteConfig{
		{HeroVariant: "explode"},
		{HeroVideoURL: "http://insecure/x.mp4"},
		{Fleet: []model.FleetEntry{{Name: "", Class: "sedan"}}},
		{Fleet: []model.FleetEntry{{Name: "X", Class: "hovercraft"}}},
		{Fleet: []model.FleetEntry{{Name: "X", StockSlot: "nope"}}},
		{TrustedBy: []string{"A", "a"}},                                // dupe (case-insensitive)
		{TrustedBy: []string{strings.Repeat("x", 61)}},                 // over cap
		{FAQs: []model.SiteFAQ{{Q: "q", A: ""}}},                       // incomplete
		{FAQs: []model.SiteFAQ{{Q: "q", A: strings.Repeat("a", 601)}}}, // over cap
		{Fleet: make([]model.FleetEntry, 9)},                           // over max
	}
	for i, sc := range bad {
		if err := ValidateSiteConfig(sc); err == nil {
			t.Errorf("bad config %d accepted", i)
		} else if err != httpx.ErrValidation {
			t.Errorf("bad config %d: want ErrValidation, got %v", i, err)
		}
	}
}

func TestGenerateStoryAndFAQs75(t *testing.T) {
	tnt := &model.Tenant{Name: "Taylor Concierge"}
	areas := []model.ServiceArea{{Name: "Lisbon"}, {Name: "Cascais"}}
	title, body := generateStory(tnt, "", areas, "en")
	if title != "Taylor Concierge" || !strings.Contains(body, "Lisbon") {
		t.Fatalf("story not derived from real data: %q / %q", title, body)
	}
	faqs := generateFAQs(tnt, nil, areas, []string{"stripe"})
	joined := ""
	for _, f := range faqs {
		joined += f.Q + " " + f.A + "\n"
	}
	for _, want := range []string{"Lisbon", "Cascais", "payment link"} {
		if !strings.Contains(joined, want) {
			t.Errorf("FAQs missing fact %q", want)
		}
	}
	// No live rails → no payment claim (honesty rule).
	faqsNoPay := generateFAQs(tnt, nil, areas, nil)
	for _, f := range faqsNoPay {
		if strings.Contains(f.A, "payment link") {
			t.Error("payment FAQ rendered without a live rail")
		}
	}
}

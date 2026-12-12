package server_test

// Phase 77: visual QA harness for the v3 template. Renders the landing
// page for every design package x hero variant combination and writes the
// HTML to $SITE_QA_DIR so a headless browser can screenshot the matrix.
// Skips in CI (no SITE_QA_DIR) — this is a human/staging QA tool, not a
// gate. Gates live in site75_test.go.

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestVisualQAMatrix77(t *testing.T) {
	dir := os.Getenv("SITE_QA_DIR")
	if dir == "" {
		t.Skip("SITE_QA_DIR unset — visual QA harness only runs on demand")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	env := newEnv(t)
	seedLisbonTenant(t, env)

	// Rich content so every v3 section renders: fleet, marquee, FAQs,
	// story copy. PUT replaces site_config WHOLESALE — every write must
	// carry the full object, so we mutate one canonical map.
	cfg := map[string]any{
		"locales": []string{"pt-PT", "en"},
		"fleet": []map[string]any{
			{"name": "Mercedes S-Class", "class": "sedan", "blurb": "Chauffeured executive saloon."},
			{"name": "Mercedes V-Class", "class": "van", "blurb": "Six seats, luggage for days."},
			{"name": "Range Rover Autobiography", "class": "suv"},
		},
		"trusted_by": []string{"Four Seasons", "Tivoli Hotels", "Altis", "Vila Vita Parc"},
		"faqs": []map[string]any{
			{"q": "How do I book?", "a": "Send a request here or on WhatsApp — we confirm within minutes."},
			{"q": "Do you serve the airport?", "a": "Yes, meet-and-greet at arrivals with flight tracking."},
		},
		"content_blocks": map[string]map[string]string{
			"story_title": {"pt-PT": "A nossa história", "en": "Our story"},
			"story_body": {
				"pt-PT": "Desde 2012 que movemos Lisboa com discrição — motoristas profissionais, frota própria, e um padrão que os hotéis de cinco estrelas recomendam.",
				"en":    "Moving Lisbon with discretion since 2012 — professional chauffeurs, our own fleet, and a standard five-star hotels recommend.",
			},
		},
	}

	packs := []string{"noir-royale", "editorial-light", "ivory-brass", "lagos-modern"}
	heros := []string{"fullbleed", "split", "typographic"}
	// video hero is covered separately (needs a real https asset URL).

	for _, pack := range packs {
		for _, hero := range heros {
			cfg["theme"] = map[string]any{"preset": pack}
			cfg["hero_variant"] = hero
			env.do("PUT", "/v1/tenant", env.tenantID, map[string]any{
				"site_config": cfg,
			}, http.StatusOK, nil)
			code, _, body := getHost(t, env.server.URL, "/site/taylor/", "", "", "")
			if code != http.StatusOK {
				t.Fatalf("%s/%s: got %d", pack, hero, code)
			}
			name := pack + "__" + hero + ".html"
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

package domain

// Phase 75: site-engine quality overhaul — art-direction packages, hero
// variants, motion levels, and the curated stock imagery library.
//
// The Phase 30 contract holds and is extended: theme = tokens, design =
// structure, and NO layout logic depends on stored state (everything is
// validated on every write path, so the public site can never render
// broken CSS from tenant input).
//
// Back-compat: the legacy Phase 30 gallery (StudioPresets, 5 presets,
// noir-gold first) is frozen — existing tenants and tests keep their
// exact rendering. The v2 packages live in StudioPacks(); a theme whose
// preset names a v2 pack resolves through the pack, a legacy preset
// resolves through its token mapping, and every Phase 75 token field
// overrides individually on top of either.

import (
	"hash/fnv"
	"strings"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// ResolvedTheme is the complete token set the v3 template consumes.
// Every field is always populated after resolution — the template never
// branches on empties.
type ResolvedTheme struct {
	Name          string `json:"name"`
	Ink           string `json:"ink"`
	InkMuted      string `json:"ink_muted"`
	Accent        string `json:"accent"`
	OnAccent      string `json:"on_accent"`
	Surface       string `json:"surface"`
	SurfaceRaised string `json:"surface_raised"`
	Hairline      string `json:"hairline"`
	Radius        string `json:"radius"`
	FontDisplay   string `json:"font_display"` // CSS font-family stack
	FontBody      string `json:"font_body"`
	FontsURL      string `json:"fonts_url"` // Google Fonts css2 href, "" = system stacks only
	Motion        string `json:"motion"`    // full | subtle | none
}

// PresetPack is a Phase 75 art-direction package: tokens + type pairing
// + motion level, curated as one taste decision, not a bag of knobs.
type PresetPack struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Resolved    ResolvedTheme
}

func fontStack(display string) (string, string, string) {
	switch display {
	case "cormorant":
		return "'Cormorant Garamond',Georgia,'Times New Roman',serif",
			"'Inter',system-ui,-apple-system,sans-serif",
			"https://fonts.googleapis.com/css2?family=Cormorant+Garamond:ital,wght@0,400;0,500;0,600;1,400&family=Inter:wght@400;500;600&display=swap"
	case "fraunces":
		return "'Fraunces',Georgia,'Times New Roman',serif",
			"'Inter',system-ui,-apple-system,sans-serif",
			"https://fonts.googleapis.com/css2?family=Fraunces:opsz,wght@9..144,400;9..144,500;9..144,600&family=Inter:wght@400;500;600&display=swap"
	case "playfair":
		return "'Playfair Display',Georgia,'Times New Roman',serif",
			"'Jost',system-ui,-apple-system,sans-serif",
			"https://fonts.googleapis.com/css2?family=Playfair+Display:ital,wght@0,400;0,500;0,600;1,400&family=Jost:wght@400;500;600&display=swap"
	default: // system serif/sans — the zero-network-dependency option
		return "Georgia,'Times New Roman',serif",
			"system-ui,-apple-system,sans-serif", ""
	}
}

func pack(name, desc, ink, muted, accent, onAccent, surface, raised, hairline, radius, display, motion string) PresetPack {
	fd, fb, fu := fontStack(display)
	return PresetPack{Name: name, Description: desc, Resolved: ResolvedTheme{
		Name: name, Ink: ink, InkMuted: muted, Accent: accent,
		OnAccent: onAccent, Surface: surface, SurfaceRaised: raised,
		Hairline: hairline, Radius: radius, FontDisplay: fd,
		FontBody: fb, FontsURL: fu, Motion: motion,
	}}
}

// studioPacks is the Phase 75 curated gallery. "noir-royale" is the new
// default look for tenants without a theme: dark editorial luxury,
// brass accent, Cormorant display — the direct answer to the
// taylortravelmanagement.com benchmark.
var studioPacks = []PresetPack{
	pack("noir-royale",
		"Dark editorial luxury — near-black hero, brass accents, Cormorant display, full motion.",
		"#0d1321", "#8b93a3", "#c9a24b", "#0d1321", "#f7f5f0", "#ffffff", "#e3ddc9", "10px", "cormorant", "full"),
	pack("editorial-light",
		"Paper-light magazine layout — oversized Fraunces display, hairline rules, quiet motion.",
		"#1a1a18", "#6f6a5e", "#8a6d3b", "#ffffff", "#faf8f4", "#ffffff", "#e5e0d4", "2px", "fraunces", "subtle"),
	pack("ivory-brass",
		"Warm hospitality — ivory surfaces, deep umber ink, brass detail, Cormorant display.",
		"#26211a", "#7d7466", "#a5854a", "#26211a", "#f6f1e7", "#fffdf8", "#e7dcc6", "12px", "cormorant", "subtle"),
	pack("lagos-modern",
		"Contemporary African premium — deep teal ink, amber accent, Playfair display, full motion.",
		"#101c26", "#7c8a94", "#e0a458", "#101c26", "#f5f7f6", "#ffffff", "#dbe2e0", "10px", "playfair", "full"),
}

// StudioPacks returns the Phase 75 package gallery.
func StudioPacks() []PresetPack { return studioPacks }

// legacyTokenMap lifts each frozen Phase 30 preset onto the v2 token set
// so old themes render through the new template with identical intent.
func legacyTokenMap(p StudioPreset) ResolvedTheme {
	fd, fb, fu := fontStack("") // legacy presets keep system stacks
	radius := "8px"
	if p.Corners == "sharp" {
		radius = "0"
	}
	return ResolvedTheme{
		Name: p.Name, Ink: p.Primary, InkMuted: "#5b6672",
		Accent: p.Accent, OnAccent: p.Primary, Surface: "#faf9f6",
		SurfaceRaised: "#ffffff", Hairline: "#e3ddc9", Radius: radius,
		FontDisplay: fd, FontBody: fb, FontsURL: fu, Motion: "subtle",
	}
}

// MotionLevels enumerates the motion grammar.
var MotionLevels = map[string]bool{"": true, "full": true, "subtle": true, "none": true}

// ResolveThemeV2 returns the complete effective token set. Resolution
// order: v2 pack by name → legacy preset mapping → default pack
// (noir-royale); then individual token overrides on top.
func ResolveThemeV2(t *model.SiteTheme) ResolvedTheme {
	base := studioPacks[0].Resolved
	if t != nil {
		found := false
		for _, p := range studioPacks {
			if p.Name == t.Preset {
				base = p.Resolved
				found = true
				break
			}
		}
		if !found {
			for _, lp := range studioPresets {
				if lp.Name == t.Preset {
					base = legacyTokenMap(lp)
					found = true
					break
				}
			}
		}
		// Token overrides (Phase 30 + Phase 75 fields).
		if t.Primary != "" {
			base.Ink = t.Primary
		}
		if t.Accent != "" {
			base.Accent = t.Accent
		}
		if t.Font == "sans" {
			// Legacy font switch: swap display to the body stack.
			base.FontDisplay = base.FontBody
		}
		if t.Corners == "sharp" {
			base.Radius = "0"
		} else if t.Corners == "rounded" && base.Radius == "0" {
			base.Radius = "8px"
		}
		if t.InkMuted != "" {
			base.InkMuted = t.InkMuted
		}
		if t.Surface != "" {
			base.Surface = t.Surface
		}
		if t.SurfaceRaised != "" {
			base.SurfaceRaised = t.SurfaceRaised
		}
		if t.OnAccent != "" {
			base.OnAccent = t.OnAccent
		}
		if t.Hairline != "" {
			base.Hairline = t.Hairline
		}
		if t.Motion != "" {
			base.Motion = t.Motion
		}
	}
	return base
}

// ValidateThemeV2 extends ValidateTheme with the Phase 75 tokens. Called
// from ValidateSiteConfig after the legacy validation passes; also
// accepts v2 pack names in Preset (legacy ValidateTheme only knows the
// frozen five, so pack names are whitelisted here first).
func ValidateThemeV2(t *model.SiteTheme) error {
	if t == nil {
		return nil
	}
	preset := strings.ToLower(strings.TrimSpace(t.Preset))
	if preset != "" && preset != "custom" {
		known := false
		for _, p := range studioPacks {
			if p.Name == preset {
				known = true
				break
			}
		}
		if !known {
			for _, p := range studioPresets {
				if p.Name == preset {
					known = true
					break
				}
			}
		}
		if !known {
			return httpx.ErrValidation
		}
	}
	for _, c := range []string{t.InkMuted, t.Surface, t.SurfaceRaised, t.OnAccent, t.Hairline} {
		if c != "" && !hexColor.MatchString(c) {
			return httpx.ErrValidation
		}
	}
	if !MotionLevels[t.Motion] {
		return httpx.ErrValidation
	}
	return nil
}

// HeroVariants enumerates the landing hero compositions (Phase 75).
var HeroVariants = map[string]bool{
	"": true, "fullbleed": true, "split": true, "video": true, "typographic": true,
}

// FleetClasses enumerates vehicle classes for the showcase + stock slots.
var FleetClasses = map[string]bool{
	"": true, "sedan": true, "suv": true, "van": true, "minibus": true, "coach": true,
}

const (
	MaxFleetEntries   = 8
	MaxTrustedBy      = 12
	MaxTrustedByRunes = 60
	MaxSiteFAQs       = 8
	maxFAQRunesQ      = 160
	maxFAQRunesA      = 600
	maxFleetNameRunes = 60
	maxFleetBlurb     = 200
)

// ValidateSiteV2 validates the Phase 75 site_config fields. Called from
// ValidateSiteConfig on every write path.
func ValidateSiteV2(sc *model.SiteConfig) error {
	if sc == nil {
		return nil
	}
	variant := strings.ToLower(strings.TrimSpace(sc.HeroVariant))
	if !HeroVariants[variant] {
		return httpx.ErrValidation
	}
	sc.HeroVariant = variant
	if sc.HeroVideoURL != "" && !strings.HasPrefix(sc.HeroVideoURL, "https://") {
		return httpx.ErrValidation // https only — a mixed-content hero is a broken hero
	}
	if len(sc.Fleet) > MaxFleetEntries || len(sc.TrustedBy) > MaxTrustedBy ||
		len(sc.FAQs) > MaxSiteFAQs {
		return httpx.ErrValidation
	}
	for i, f := range sc.Fleet {
		if strings.TrimSpace(f.Name) == "" || len([]rune(f.Name)) > maxFleetNameRunes ||
			len([]rune(f.Blurb)) > maxFleetBlurb || !FleetClasses[f.Class] ||
			strings.ContainsAny(f.Name+f.Blurb, "<>") {
			return httpx.ErrValidation
		}
		if f.StockSlot != "" && !StockSlots()[f.StockSlot] {
			return httpx.ErrValidation
		}
		sc.Fleet[i].Name = strings.TrimSpace(f.Name)
	}
	seenTrusted := map[string]bool{}
	keep := sc.TrustedBy[:0]
	for _, name := range sc.TrustedBy {
		name = strings.TrimSpace(name)
		if name == "" || len([]rune(name)) > MaxTrustedByRunes ||
			strings.ContainsAny(name, "<>") || seenTrusted[strings.ToLower(name)] {
			return httpx.ErrValidation
		}
		seenTrusted[strings.ToLower(name)] = true
		keep = append(keep, name)
	}
	sc.TrustedBy = keep
	for _, f := range sc.FAQs {
		if strings.TrimSpace(f.Q) == "" || strings.TrimSpace(f.A) == "" ||
			len([]rune(f.Q)) > maxFAQRunesQ || len([]rune(f.A)) > maxFAQRunesA ||
			strings.ContainsAny(f.Q+f.A, "<>") {
			return httpx.ErrValidation
		}
	}
	return nil
}

// stockPick deterministically chooses one URL from a slot list per
// tenant — sibling tenants on one market don't all ship the same photo.
func stockPick(urls []string, tenantID string) string {
	if len(urls) == 0 {
		return ""
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(tenantID))
	return urls[int(h.Sum32())%len(urls)]
}

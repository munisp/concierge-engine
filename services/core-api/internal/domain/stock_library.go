package domain

// Phase 75: the curated stock imagery library.
//
// The single biggest reason tenant sites looked cheap: no photography.
// Tenants don't have photo shoots, so an empty hero_image_id rendered a
// flat gradient. The library ships vetted, license-safe CDN imagery
// (images.unsplash.com — Unsplash license allows commercial use without
// attribution) organized by SLOT × MARKET; tenant uploads always win
// per slot, and a fully-art-directed tenant opts out wholesale via
// site_config.stock_opt_out.
//
// Honesty note: stock imagery is presentation, not a claim — the engine
// never labels a library photo as the tenant's own fleet in copy, and
// JSON-LD/OG only reference imagery that is actually rendered.
//
// Deterministic per tenant (fnv of tenant id): siblings on the same
// market don't all launch with the identical hero.

import (
	"fmt"
	"strings"
)

// uns builds an optimized Unsplash CDN URL: width-capped, auto format
// (AVIF/WebP negotiation via fm=auto), quality-floored, cropped.
func uns(id string, w int) string {
	return fmt.Sprintf("https://images.unsplash.com/%s?auto=format&fit=crop&w=%d&q=70", id, w)
}

// stockEntry is one candidate photograph for a slot.
type stockEntry struct {
	id     string
	market string // "PT" | "NG" | "" (universal)
}

// stockLibrary: slot → candidates. IDs are stable Unsplash photo ids.
var stockLibrary = map[string][]stockEntry{
	"hero": {
		{"photo-1513635269975-59663e0ac1ad", "PT"}, // Lisbon waterfront
		{"photo-1555881400-74d7acaacd8b", "PT"},    // Lisbon tram
		{"photo-1618828665011-0abd973f7bb8", "NG"}, // Lagos skyline
		{"photo-1577948000111-9c970dfe3743", "NG"}, // Lekki-Ikoyi bridge
		{"photo-1449965408869-eaa3f722e40d", ""},   // open-road driving
	},
	"fleet-sedan": {
		{"photo-1555215695-3004980ad54e", ""},    // black executive sedan
		{"photo-1563720223185-11003d516935", ""}, // luxury cockpit detail
	},
	"fleet-suv": {
		{"photo-1568605117036-5fe5e7bab0b7", ""}, // premium SUV, studio
		{"photo-1519641471654-76ce0107ad1b", ""}, // luxury 4x4
	},
	"fleet-van": {
		{"photo-1464219789935-c2d9d9aba644", ""}, // executive van, road
	},
	"fleet-minibus": {
		{"photo-1544620347-c4fd4a3d5957", ""}, // coach side profile
	},
	"fleet-coach": {
		{"photo-1570125909232-eb263c188f7e", ""}, // touring coach
	},
	"airport": {
		{"photo-1436491865332-7a61a109cc05", ""}, // wing over sunset
	},
	"city": {
		{"photo-1513635269975-59663e0ac1ad", "PT"},
		{"photo-1618828665011-0abd973f7bb8", "NG"},
		{"photo-1449824913935-59a10b8d2000", ""}, // generic avenue dusk
	},
	"gallery-1": {{"photo-1503376780353-7e6692767b70", ""}}, // sports car night
	"gallery-2": {{"photo-1555215695-3004980ad54e", ""}},
	"gallery-3": {{"photo-1436491865332-7a61a109cc05", ""}},
	"gallery-4": {{"photo-1449965408869-eaa3f722e40d", ""}},
}

// StockSlots enumerates the curated slots (validated on write paths).
func StockSlots() map[string]bool {
	out := map[string]bool{}
	for slot := range stockLibrary {
		out[slot] = true
	}
	return out
}

// marketOf normalizes a tenant country (ISO alpha-2) to a library
// market; unknown markets fall through to universal entries.
func marketOf(country string) string {
	c := strings.ToUpper(strings.TrimSpace(country))
	if c == "PT" || c == "NG" {
		return c
	}
	return ""
}

// StockURL resolves a slot to one deterministic CDN URL for the tenant,
// preferring market-matched photography. Empty slot = "".
func StockURL(slot, country, tenantID string, width int) string {
	entries := stockLibrary[slot]
	if len(entries) == 0 {
		return ""
	}
	if width <= 0 || width > 2400 {
		width = 1600
	}
	m := marketOf(country)
	matched := make([]string, 0, len(entries))
	universal := make([]string, 0, len(entries))
	for _, e := range entries {
		switch {
		case m != "" && e.market == m:
			matched = append(matched, uns(e.id, width))
		case e.market == "":
			universal = append(universal, uns(e.id, width))
		}
	}
	pool := matched
	if len(pool) == 0 {
		pool = universal
	}
	return stockPick(pool, tenantID)
}

// StockSrcset renders a responsive srcset for a stock slot (the
// descriptor form; the template pairs it with sizes).
func StockSrcset(slot, country, tenantID string) string {
	var parts []string
	for _, w := range []int{640, 1280, 1920} {
		if u := StockURL(slot, country, tenantID, w); u != "" {
			parts = append(parts, fmt.Sprintf("%s %dw", u, w))
		}
	}
	return strings.Join(parts, ", ")
}

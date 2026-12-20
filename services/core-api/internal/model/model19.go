package model

import (
	"sort"
	"strings"
	"time"
)

// Phase 65: partner rate cards — negotiated per-channel pricing. One card
// per (tenant, partner, vertical): a hotel's guests pay the fixed airport
// transfer they contracted, a travel agency gets 10% off chauffeur hourly,
// a transport company farm-in carries a markup. Cards apply only to demand
// the partner SOURCED (SourcePartnerID) and every adjustment lands on the
// quote as an explicit, partner-named line — repricing is never silent.

const (
	RateCardPctDiscount = "pct_discount" // Value = percent off, 1–50
	RateCardPctMarkup   = "pct_markup"   // Value = percent on, 1–50
	RateCardFixedTotal  = "fixed_total"  // Value = fixed item subtotal, minor units; Currency required
)

// ValidRateCardKind guards the closed vocabulary.
func ValidRateCardKind(k string) bool {
	switch k {
	case RateCardPctDiscount, RateCardPctMarkup, RateCardFixedTotal:
		return true
	}
	return false
}

// MaxRateCardPct caps percentage adjustments — a deeper "discount" is a
// pricing decision for the tenant's own catalog, not a rate card.
const MaxRateCardPct = 50

type RateCard struct {
	TenantID  string `json:"tenant_id"`
	PartnerID string `json:"partner_id"`
	Vertical  string `json:"vertical"`
	Kind      string `json:"kind"`
	Value     int64  `json:"value"` // percent (1–50) or minor units (fixed_total)
	Currency  string `json:"currency,omitempty"`
	// Conditions (DDPortugal PRT-04/PRT-08, 2026-12-21): all optional. A card with none is the partner's base
	// card for the vertical; several cards per vertical may stand side by side, and at quote time the most
	// specific card whose conditions all hold for the item wins. Dates and times are the business's own zone.
	VehicleClass string    `json:"vehicle_class,omitempty"`
	ValidFrom    string    `json:"valid_from,omitempty"` // YYYY-MM-DD, first day the card applies
	ValidTo      string    `json:"valid_to,omitempty"`   // YYYY-MM-DD, last day (inclusive): an ended card stays as history
	Days         string    `json:"days,omitempty"`       // comma list of mon..sun
	TimeFrom     string    `json:"time_from,omitempty"`  // HH:MM pickup time from
	TimeTo       string    `json:"time_to,omitempty"`    // HH:MM pickup time before; earlier than TimeFrom = past midnight
	RuleKey      string    `json:"rule_key"`             // the conditions as one key; "" = base card
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

var rateCardDays = map[string]time.Weekday{"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday,
	"wed": time.Wednesday, "thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday}

// NormalizeConditions checks and tidies a card's conditions and sets its RuleKey. False = a condition is malformed.
func (c *RateCard) NormalizeConditions() bool {
	c.VehicleClass = strings.TrimSpace(c.VehicleClass)
	for _, d := range []*string{&c.ValidFrom, &c.ValidTo} {
		*d = strings.TrimSpace(*d)
		if *d != "" {
			if _, err := time.Parse("2006-01-02", *d); err != nil {
				return false
			}
		}
	}
	if c.ValidFrom != "" && c.ValidTo != "" && c.ValidTo < c.ValidFrom {
		return false
	}
	if c.Days = strings.ToLower(strings.ReplaceAll(c.Days, " ", "")); c.Days != "" {
		seen := map[string]bool{}
		var keep []string
		for _, d := range strings.Split(c.Days, ",") {
			if _, ok := rateCardDays[d]; !ok {
				return false
			}
			if !seen[d] {
				seen[d] = true
				keep = append(keep, d)
			}
		}
		sort.Slice(keep, func(i, j int) bool { return rateCardDays[keep[i]] < rateCardDays[keep[j]] })
		c.Days = strings.Join(keep, ",")
	}
	for _, t := range []*string{&c.TimeFrom, &c.TimeTo} {
		*t = strings.TrimSpace(*t)
		if *t != "" {
			if _, err := time.Parse("15:04", *t); err != nil {
				return false
			}
		}
	}
	if (c.TimeFrom == "") != (c.TimeTo == "") || (c.TimeFrom != "" && c.TimeFrom == c.TimeTo) {
		return false // a time window needs both ends
	}
	parts := []string{c.VehicleClass, c.ValidFrom, c.ValidTo, c.Days, c.TimeFrom, c.TimeTo}
	c.RuleKey = strings.Join(parts, "|")
	if strings.Trim(c.RuleKey, "|") == "" {
		c.RuleKey = ""
	}
	return true
}

// Specificity: how many conditions the card sets (the validity period counts once).
func (c *RateCard) Specificity() int {
	n := 0
	for _, v := range []string{c.VehicleClass, c.Days, c.TimeFrom} {
		if v != "" {
			n++
		}
	}
	if c.ValidFrom != "" || c.ValidTo != "" {
		n++
	}
	return n
}

// Matches says whether the card applies to an item picked up at t (already in the business's zone).
func (c *RateCard) Matches(t time.Time, vehicleClass string) bool {
	if c.VehicleClass != "" && !strings.EqualFold(c.VehicleClass, vehicleClass) {
		return false
	}
	day := t.Format("2006-01-02")
	if (c.ValidFrom != "" && day < c.ValidFrom) || (c.ValidTo != "" && day > c.ValidTo) {
		return false
	}
	if c.Days != "" {
		ok := false
		for _, d := range strings.Split(c.Days, ",") {
			if rateCardDays[d] == t.Weekday() {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	if c.TimeFrom != "" {
		hm := t.Format("15:04")
		if c.TimeFrom < c.TimeTo {
			return hm >= c.TimeFrom && hm < c.TimeTo
		}
		return hm >= c.TimeFrom || hm < c.TimeTo // past midnight
	}
	return true
}

// Ended: the card's last day is before day (YYYY-MM-DD).
func (c *RateCard) Ended(day string) bool { return c.ValidTo != "" && c.ValidTo < day }

package model

import "time"

// DDPortugal INC-01..04 (2026-12-22): partner revenue targets and baselines, growth tiers, service credits and
// the growth report. Every figure and rule is a setting.

type IncentiveSettings struct {
	TenantID string `json:"tenant_id"`
	// PeriodKind: month | quarter.
	PeriodKind string `json:"period_kind"`
	// BaselineMethod: what growth is measured against when no baseline is typed in for the partner:
	// same_period_last_year | previous_period.
	BaselineMethod string `json:"baseline_method"`
	// MinBaselineMinor: partners below this baseline earn no growth credit (too new or too small to compare).
	MinBaselineMinor int64        `json:"min_baseline_minor,omitempty"`
	Tiers            []GrowthTier `json:"tiers"`
	UpdatedAt        time.Time    `json:"updated_at"`
}

// GrowthTier: growth at or above MinGrowthPct earns a service credit of CreditPct of the period's revenue.
type GrowthTier struct {
	Key          string  `json:"key"`
	Label        string  `json:"label"`
	MinGrowthPct float64 `json:"min_growth_pct"`
	CreditPct    float64 `json:"credit_pct"`
}

// PartnerTarget: the revenue target for one partner and period; BaselineMinor (optional) overrides the
// worked-out baseline.
type PartnerTarget struct {
	TenantID      string    `json:"tenant_id"`
	PartnerID     string    `json:"partner_id"`
	Period        string    `json:"period"` // 2026-12 or 2026-Q4
	TargetMinor   int64     `json:"target_minor"`
	BaselineMinor *int64    `json:"baseline_minor,omitempty"`
	Currency      string    `json:"currency"`
	Note          string    `json:"note,omitempty"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// IncentiveAward: a growth credit given to a partner for a period, once.
type IncentiveAward struct {
	ID            string    `json:"id"`
	TenantID      string    `json:"tenant_id"`
	PartnerID     string    `json:"partner_id"`
	Period        string    `json:"period"`
	Tier          string    `json:"tier"`
	ActualMinor   int64     `json:"actual_minor"`
	BaselineMinor int64     `json:"baseline_minor"`
	GrowthPct     float64   `json:"growth_pct"`
	CreditMinor   int64     `json:"credit_minor"`
	Currency      string    `json:"currency"`
	FolioID       string    `json:"folio_id,omitempty"`
	Status        string    `json:"status"` // applied | pending (no issued statement for the period yet)
	CreatedBy     string    `json:"created_by,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	AppliedAt     time.Time `json:"applied_at,omitzero"`
}

// IncentiveRow: one partner's growth for one period (INC-04).
type IncentiveRow struct {
	PartnerID        string          `json:"partner_id"`
	PartnerName      string          `json:"partner_name"`
	Period           string          `json:"period"`
	Currency         string          `json:"currency"`
	BaselineMinor    int64           `json:"baseline_minor"`
	BaselineSource   string          `json:"baseline_source"` // typed_in | same_period_last_year | previous_period
	TargetMinor      int64           `json:"target_minor,omitempty"`
	ActualMinor      int64           `json:"actual_minor"`
	Bookings         int             `json:"bookings"`
	GrowthPct        float64         `json:"growth_pct"`
	TargetPct        float64         `json:"target_pct,omitempty"` // actual / target
	Tier             string          `json:"tier,omitempty"`
	TierLabel        string          `json:"tier_label,omitempty"`
	CreditMinor      int64           `json:"credit_minor,omitempty"`
	NextTierLabel    string          `json:"next_tier_label,omitempty"`
	NextTierGapMinor int64           `json:"next_tier_gap_minor,omitempty"` // more revenue needed to reach it
	Eligible         bool            `json:"eligible"`
	PeriodOver       bool            `json:"period_over"`
	Award            *IncentiveAward `json:"award,omitempty"`
}

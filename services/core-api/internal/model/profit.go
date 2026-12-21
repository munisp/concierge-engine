package model

import "time"

// DDPortugal Release 2 (2026-12-21): profitability per booking. Every part of the formula is a setting,
// because the business decides which costs count and how overheads are shared.

const (
	EntryCost  = "cost"  // money the business spent on a booking (fuel, tolls, parking, a supplier...)
	EntryExtra = "extra" // money the client is charged on top of the fare (waiting time, extra km...)
)

// MoneyEntry is one cost or extra on one booking.
type MoneyEntry struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id"`
	BookingID   string    `json:"booking_id"`
	Side        string    `json:"side"`     // cost | extra
	Category    string    `json:"category"` // a key from ProfitSettings.CostCategories or .ExtraRates
	Quantity    float64   `json:"quantity,omitempty"`
	UnitMinor   int64     `json:"unit_minor,omitempty"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	Note        string    `json:"note,omitempty"`
	OnStatement bool      `json:"on_statement,omitempty"` // extra: added to the partner's open statement
	CreatedBy   string    `json:"created_by,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// CostCategory: a kind of direct cost. Counts=false keeps it on record but out of the contribution.
type CostCategory struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Counts bool   `json:"counts"`
}

// ExtraRate: a kind of extra charge. Unit is minute | hour | km | each. AtCost extras (tolls, parking)
// are charged at what was paid, so the amount is typed in, not worked out from a rate.
type ExtraRate struct {
	Key       string  `json:"key"`
	Label     string  `json:"label"`
	Unit      string  `json:"unit"`
	UnitMinor int64   `json:"unit_minor"`
	FreeUnits float64 `json:"free_units,omitempty"` // e.g. the first 60 minutes of waiting are free
	AtCost    bool    `json:"at_cost,omitempty"`
}

// Overhead: how the business's fixed costs are shared across bookings.
// Method: none | per_booking (AmountMinor each) | pct_revenue (Pct of net revenue) | per_hour (AmountMinor per service hour).
type Overhead struct {
	Method      string  `json:"method"`
	AmountMinor int64   `json:"amount_minor,omitempty"`
	Pct         float64 `json:"pct,omitempty"`
}

type ProfitSettings struct {
	TenantID       string         `json:"tenant_id"`
	CostCategories []CostCategory `json:"cost_categories"`
	ExtraRates     []ExtraRate    `json:"extra_rates"`
	// ChauffeurPayPct: the share of the fare (net of VAT) paid to the business's own chauffeurs, counted as a
	// cost automatically when one of them drives. 0 = enter chauffeur pay by hand.
	ChauffeurPayPct float64 `json:"chauffeur_pay_pct,omitempty"`
	// SkipPartnerPayouts: leave partner payouts (commission, payment to a partner who drove) out of the costs.
	SkipPartnerPayouts bool      `json:"skip_partner_payouts,omitempty"`
	Overhead           Overhead  `json:"overhead"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// BookingProfit is the contribution worked out for one booking. All amounts are in Currency, net of VAT.
type BookingProfit struct {
	BookingID         string           `json:"booking_id"`
	RequestID         string           `json:"request_id"`
	State             string           `json:"state"`
	Currency          string           `json:"currency"`
	PickupAt          time.Time        `json:"pickup_at,omitzero"`
	Channel           string           `json:"channel"`
	PartnerID         string           `json:"partner_id,omitempty"`
	PartnerName       string           `json:"partner_name,omitempty"`
	VehicleID         string           `json:"vehicle_id,omitempty"`
	VehicleLabel      string           `json:"vehicle_label,omitempty"`
	ChauffeurID       string           `json:"chauffeur_id,omitempty"`
	ChauffeurName     string           `json:"chauffeur_name,omitempty"`
	ServiceName       string           `json:"service_name,omitempty"`
	FareMinor         int64            `json:"fare_minor"`   // fare after discounts, or the cancellation fee; net of VAT
	ExtrasMinor       int64            `json:"extras_minor"` // net of VAT
	VATMinor          int64            `json:"vat_minor"`    // VAT on fare + extras, left out of revenue
	RevenueMinor      int64            `json:"revenue_minor"`
	Costs             []ProfitCostLine `json:"costs"`
	CostsMinor        int64            `json:"costs_minor"` // only the costs that count
	ContributionMinor int64            `json:"contribution_minor"`
	OverheadMinor     int64            `json:"overhead_minor"`
	NetMinor          int64            `json:"net_minor"`
	MarginPct         float64          `json:"margin_pct"` // contribution / revenue
	Notes             []string         `json:"notes,omitempty"`
}

type ProfitCostLine struct {
	Category    string `json:"category"`
	Label       string `json:"label"`
	AmountMinor int64  `json:"amount_minor"`
	Counts      bool   `json:"counts"`
	Auto        bool   `json:"auto,omitempty"` // worked out (payouts, chauffeur share), not typed in
}

type ProfitRow struct {
	Key               string  `json:"key"`
	Label             string  `json:"label"`
	Currency          string  `json:"currency"`
	Bookings          int     `json:"bookings"`
	RevenueMinor      int64   `json:"revenue_minor"`
	CostsMinor        int64   `json:"costs_minor"`
	ContributionMinor int64   `json:"contribution_minor"`
	OverheadMinor     int64   `json:"overhead_minor"`
	NetMinor          int64   `json:"net_minor"`
	MarginPct         float64 `json:"margin_pct"`
}

type ProfitReport struct {
	Group   string      `json:"group"` // channel | partner | vehicle | chauffeur | service | booking
	From    time.Time   `json:"from"`
	To      time.Time   `json:"to"`
	Rows    []ProfitRow `json:"rows"`
	Totals  []ProfitRow `json:"totals"` // one per currency, never blended
	Formula string      `json:"formula"`
}

// DeskLimits (PRT-05): what a partner may book on its desk. DefaultMinNoticeHours applies to every partner
// without its own figure; ServiceIDs empty = every active service.
type DeskLimits struct {
	TenantID              string         `json:"tenant_id"`
	DefaultMinNoticeHours int            `json:"default_min_notice_hours,omitempty"`
	Partners              []PartnerLimit `json:"partners"`
	UpdatedAt             time.Time      `json:"updated_at"`
}

type PartnerLimit struct {
	PartnerID      string   `json:"partner_id"`
	MinNoticeHours int      `json:"min_notice_hours,omitempty"` // 0 = the business default
	ServiceIDs     []string `json:"service_ids,omitempty"`
}

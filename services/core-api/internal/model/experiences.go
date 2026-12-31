package model

// DDPortugal CON-01..04 (2026-12-30): suppliers of experiences, the experiences they run, and experiences added
// to a booking (cross-sell). Prices are what the client pays; costs are what the supplier is paid.

import "time"

// SupplierTerms: a partner's terms as a supplier of experiences.
type SupplierTerms struct {
	TenantID          string    `json:"tenant_id"`
	PartnerID         string    `json:"partner_id"`
	PartnerName       string    `json:"partner_name,omitempty"`
	CommissionPct     float64   `json:"commission_pct"`               // what we keep of the supplier's public price, for information
	PaymentDays       int       `json:"payment_days"`                 // we pay the supplier this many days after the experience
	CancellationTerms string    `json:"cancellation_terms,omitempty"` // in the supplier's words
	ContactName       string    `json:"contact_name,omitempty"`
	ContactPhone      string    `json:"contact_phone,omitempty"`
	ContactEmail      string    `json:"contact_email,omitempty"`
	Notes             string    `json:"notes,omitempty"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// Experience: something a supplier runs that we sell (a wine tour, a boat trip), with when it runs.
type Experience struct {
	ID              string    `json:"id"`
	TenantID        string    `json:"tenant_id"`
	SupplierID      string    `json:"supplier_id"` // a partner
	SupplierName    string    `json:"supplier_name,omitempty"`
	Name            string    `json:"name"`
	Description     string    `json:"description,omitempty"`
	PriceMinor      int64     `json:"price_minor"` // per guest
	CostMinor       int64     `json:"cost_minor"`  // per guest, paid to the supplier
	Currency        string    `json:"currency"`
	Weekdays        []int     `json:"weekdays"`    // 0 = Sunday … 6 = Saturday; empty = every day
	StartTimes      []string  `json:"start_times"` // "09:30", in the business's time zone
	DurationMinutes int       `json:"duration_minutes"`
	Capacity        int       `json:"capacity"`            // guests per start time
	LeadHours       int       `json:"lead_hours"`          // book at least this long before
	AddonFor        []string  `json:"addon_for,omitempty"` // offer it with bookings of these services (verticals); empty = with any
	Active          bool      `json:"active"`
	CreatedAt       time.Time `json:"created_at"`
}

// ExperienceBooking: places taken on one start time, usually as an add-on to a transport booking.
type ExperienceBooking struct {
	ID           string    `json:"id"`
	TenantID     string    `json:"tenant_id"`
	ExperienceID string    `json:"experience_id"`
	BookingID    string    `json:"booking_id,omitempty"`
	SlotAt       time.Time `json:"slot_at"`
	Guests       int       `json:"guests"`
	Status       string    `json:"status"` // BOOKED | CANCELLED
	PriceMinor   int64     `json:"price_minor"`
	CostMinor    int64     `json:"cost_minor"`
	Currency     string    `json:"currency"`
	ExtraEntryID string    `json:"extra_entry_id,omitempty"` // the booking's money lines
	CostEntryID  string    `json:"cost_entry_id,omitempty"`
	CreatedBy    string    `json:"created_by,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	// Filled on read.
	ExperienceName string `json:"experience_name,omitempty"`
}

const (
	ExperienceBooked    = "BOOKED"
	ExperienceCancelled = "CANCELLED"
	ExperienceFailed    = "FAILED" // the add did not complete (its price could not be put on the booking)
)

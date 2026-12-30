package model

import "time"

// DDPortugal FLTAPI-03 (2026-12-22): how airport pick-ups follow the flight. All of it is a setting.
type FlightRules struct {
	TenantID string `json:"tenant_id"`
	// Pick-up = landing time + BaseBufferMinutes (+ extras), at most MaxBufferMinutes after landing.
	BaseBufferMinutes        int          `json:"base_buffer_minutes"`
	HeavyLuggageExtraMinutes int          `json:"heavy_luggage_extra_minutes"`
	AssistanceExtraMinutes   int          `json:"assistance_extra_minutes"`
	OriginRules              []OriginRule `json:"origin_rules"`
	MaxBufferMinutes         int          `json:"max_buffer_minutes"`
	// MinShiftMinutes: smaller changes leave the pick-up where it is.
	MinShiftMinutes int `json:"min_shift_minutes"`
	// MoveEarlier: an early landing moves the pick-up earlier too (otherwise it stays at the booked time).
	MoveEarlier bool `json:"move_earlier,omitempty"`
	// FlagDelayMinutes: a delay this long puts the job on the dispatcher's list (the chauffeur may not be free).
	FlagDelayMinutes int `json:"flag_delay_minutes"`
	// NotifyGuest: tell the guest on WhatsApp when the pick-up moves.
	NotifyGuest bool `json:"notify_guest"`
	// AutoFollow: a confirmed booking with a flight number follows that flight automatically.
	AutoFollow bool      `json:"auto_follow,omitempty"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// OriginRule: extra minutes for flights from these airports (IATA codes), e.g. non-Schengen arrivals at passport control.
type OriginRule struct {
	Label        string   `json:"label"`
	Airports     []string `json:"airports"`
	ExtraMinutes int      `json:"extra_minutes"`
}

// FlightAttention: a flight-linked job the dispatcher should look at (long delay or cancelled flight).
type FlightAttention struct {
	BookingID    string    `json:"booking_id"`
	FlightNumber string    `json:"flight_number"`
	Status       string    `json:"status"`
	DelayMinutes int       `json:"delay_minutes"`
	Pickup       time.Time `json:"pickup,omitzero"`
	Reason       string    `json:"reason"`
	At           time.Time `json:"at"`
}

// FollowedFlight (DDPortugal FLTAPI-04): a flight a booking follows, with where its data came from and when it
// was last updated, so staff can tell current provider data from stale or timetable-only data.
type FollowedFlight struct {
	BookingID    string    `json:"booking_id,omitempty"`
	FlightNumber string    `json:"flight_number"`
	Status       string    `json:"status"`
	DelayMinutes int       `json:"delay_minutes"`
	Arrival      time.Time `json:"arrival,omitzero"`
	Pickup       time.Time `json:"pickup,omitzero"`
	Source       string    `json:"source"` // live | manual | scheduled
	UpdatedAt    time.Time `json:"updated_at"`
	Stale        bool      `json:"stale"`
	Note         string    `json:"note,omitempty"`
}

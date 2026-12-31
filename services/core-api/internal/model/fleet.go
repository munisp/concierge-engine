package model

import "time"

// DDPortugal fleet release (2026-12-22): vehicle and chauffeur records with expiry dates and downtime
// (FLT-03/04), chauffeur shifts and working limits (FLT-05), trip actuals and problems reported (DSP-08),
// punctuality (FLT-06) and the week calendar (DSP-04). Limits and warnings are settings, never hard-coded.

const (
	SubjectVehicle   = "vehicle"
	SubjectChauffeur = "chauffeur"
)

// FleetRecord is one dated fact about a vehicle or a chauffeur: an insurance policy, an inspection, a
// licence, a service, or time off the road. ExpiresAt makes it an expiry to watch; StartAt/EndAt with
// Downtime make the vehicle or chauffeur unavailable in that window.
type FleetRecord struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id"`
	SubjectKind string    `json:"subject_kind"` // vehicle | chauffeur
	SubjectID   string    `json:"subject_id"`
	Kind        string    `json:"kind"` // a key from FleetSettings.RecordKinds
	Title       string    `json:"title,omitempty"`
	Reference   string    `json:"reference,omitempty"` // policy or certificate number
	ExpiresAt   time.Time `json:"expires_at,omitzero"`
	StartAt     time.Time `json:"start_at,omitzero"`
	EndAt       time.Time `json:"end_at,omitzero"`
	Downtime    bool      `json:"downtime,omitempty"`
	CostMinor   int64     `json:"cost_minor,omitempty"`
	Currency    string    `json:"currency,omitempty"`
	Note        string    `json:"note,omitempty"`
	CreatedBy   string    `json:"created_by,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// Shift: when a chauffeur is on duty (kind "shift") or away ("off", "leave").
type Shift struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"tenant_id"`
	CrewID    string    `json:"crew_id"`
	Kind      string    `json:"kind"` // shift | off | leave
	StartAt   time.Time `json:"start_at"`
	EndAt     time.Time `json:"end_at"`
	Note      string    `json:"note,omitempty"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// TripLogEntry: a status change with its time, a problem the chauffeur or staff reported, or the distance driven.
type TripLogEntry struct {
	ID           string    `json:"id"`
	TenantID     string    `json:"tenant_id"`
	AssignmentID string    `json:"assignment_id"`
	Kind         string    `json:"kind"`           // status | exception | distance
	Value        string    `json:"value"`          // the status, the problem kind, or the km
	Note         string    `json:"note,omitempty"` // free text
	By           string    `json:"by,omitempty"`   // chauffeur | staff e-mail
	At           time.Time `json:"at"`
}

// RecordKind: a kind of record the business keeps. Expires=true makes it an expiry to watch.
type RecordKind struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Subject string `json:"subject"` // vehicle | chauffeur
	Expires bool   `json:"expires"`
}

type FleetSettings struct {
	TenantID    string       `json:"tenant_id"`
	RecordKinds []RecordKind `json:"record_kinds"`
	// ExpiryWarnDays: how far ahead an expiry shows as "due soon".
	ExpiryWarnDays int `json:"expiry_warn_days"`
	// Working limits; 0 = no limit.
	MaxDayHours  float64 `json:"max_day_hours,omitempty"`
	MaxWeekHours float64 `json:"max_week_hours,omitempty"`
	// RequireShift: warn when a chauffeur is given a job outside their shifts.
	RequireShift bool `json:"require_shift,omitempty"`
	// GateMode: what happens when an assignment breaks a rule: "warn" (assign and show the warning) or "block".
	GateMode string `json:"gate_mode"`
	// PunctualityGraceMinutes: arriving this late still counts as on time.
	PunctualityGraceMinutes int `json:"punctuality_grace_minutes"`
	// ExceptionKinds: what a chauffeur can report on a trip.
	ExceptionKinds []RecordKind `json:"exception_kinds"`
	// AutoWaitingExtra: when the guest boards, charge waiting time automatically (the "waiting" extra price
	// and free allowance from the profitability settings) from the later of pick-up time and arrival.
	AutoWaitingExtra bool `json:"auto_waiting_extra,omitempty"`
	// OperatingHoursPerDay: the hours a vehicle could be working each day, for utilisation (default 24).
	OperatingHoursPerDay float64   `json:"operating_hours_per_day"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// FleetAlert: a record that has expired or will soon.
type FleetAlert struct {
	SubjectKind string    `json:"subject_kind"`
	SubjectID   string    `json:"subject_id"`
	SubjectName string    `json:"subject_name"`
	Kind        string    `json:"kind"`
	KindLabel   string    `json:"kind_label"`
	RecordID    string    `json:"record_id,omitempty"`
	ExpiresAt   time.Time `json:"expires_at,omitzero"`
	Days        int       `json:"days"`  // days left; negative = expired that many days ago
	State       string    `json:"state"` // expired | due_soon | missing
}

// TripActuals: what really happened on one trip.
type TripActuals struct {
	AssignmentID    string         `json:"assignment_id"`
	BookingID       string         `json:"booking_id"`
	ScheduledPickup time.Time      `json:"scheduled_pickup,omitzero"`
	StartedAt       time.Time      `json:"started_at,omitzero"` // set off to the pick-up
	ArrivedAt       time.Time      `json:"arrived_at,omitzero"`
	OnBoardAt       time.Time      `json:"on_board_at,omitzero"`
	CompletedAt     time.Time      `json:"completed_at,omitzero"`
	LateMinutes     int            `json:"late_minutes"`    // arrival after the pick-up time; 0 if early
	WaitingMinutes  int            `json:"waiting_minutes"` // from the later of pick-up time and arrival, to boarding
	TripMinutes     int            `json:"trip_minutes"`    // boarding to drop-off
	DistanceKm      float64        `json:"distance_km,omitempty"`
	OnTime          *bool          `json:"on_time,omitempty"`
	Exceptions      []TripLogEntry `json:"exceptions"`
	Log             []TripLogEntry `json:"log"`
}

type UtilisationRow struct {
	VehicleID      string  `json:"vehicle_id"`
	Label          string  `json:"label"`
	Trips          int     `json:"trips"`
	BusyHours      float64 `json:"busy_hours"`
	DowntimeHours  float64 `json:"downtime_hours"`
	AvailableHours float64 `json:"available_hours"`
	UtilisationPct float64 `json:"utilisation_pct"`
}

type HoursRow struct {
	CrewID        string  `json:"crew_id"`
	Name          string  `json:"name"`
	Week          string  `json:"week"` // ISO week, e.g. 2026-W52
	ShiftHours    float64 `json:"shift_hours"`
	AssignedHours float64 `json:"assigned_hours"`
	MaxDayHours   float64 `json:"max_day_hours"` // the longest day that week
	OverDay       bool    `json:"over_day,omitempty"`
	OverWeek      bool    `json:"over_week,omitempty"`
}

type PunctualityRow struct {
	CrewID         string  `json:"crew_id"`
	Name           string  `json:"name"`
	Trips          int     `json:"trips"` // trips with an arrival time
	OnTime         int     `json:"on_time"`
	Late           int     `json:"late"`
	OnTimePct      float64 `json:"on_time_pct"`
	AvgLateMinutes float64 `json:"avg_late_minutes"` // over the late trips
	Exceptions     int     `json:"exceptions"`
	// DDPortugal FLT-06: guest reviews of this chauffeur's trips in the period.
	Reviews   int     `json:"reviews"`
	AvgRating float64 `json:"avg_rating,omitempty"`
}

// CalendarBlock: one bar on the week calendar.
type CalendarBlock struct {
	Row       string    `json:"row"`      // vehicle or chauffeur id
	RowKind   string    `json:"row_kind"` // vehicle | chauffeur
	Kind      string    `json:"kind"`     // job | shift | off | leave | downtime
	Label     string    `json:"label"`
	StartAt   time.Time `json:"start_at"`
	EndAt     time.Time `json:"end_at"`
	BookingID string    `json:"booking_id,omitempty"`
	Status    string    `json:"status,omitempty"`
}

type Calendar struct {
	From   time.Time       `json:"from"`
	To     time.Time       `json:"to"`
	Rows   []CalendarRow   `json:"rows"`
	Blocks []CalendarBlock `json:"blocks"`
}

type CalendarRow struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

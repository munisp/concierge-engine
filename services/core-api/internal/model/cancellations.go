package model

import "time"

// Cancellation charges (DDPortugal BKG-08, 2026-12-21): what a cancelled or no-show booking costs under the
// business's policy, recorded once per booking. The fee is never taken from a card automatically: a bill-to-desk
// booking's statement line becomes the fee; for a card-paid booking the record says what to keep and what to refund.
const (
	CancelKindLate   = "late_cancellation"
	CancelKindFree   = "free_cancellation"
	CancelKindNoShow = "no_show"
)

type CancellationCharge struct {
	TenantID      string    `json:"tenant_id"`
	BookingID     string    `json:"booking_id"`
	RequestID     string    `json:"request_id"`
	Kind          string    `json:"kind"`
	BookingMinor  int64     `json:"booking_minor"` // the booking total the fee is worked out from
	FeePct        int       `json:"fee_pct"`
	FeeMinor      int64     `json:"fee_minor"`
	Currency      string    `json:"currency"`
	HoursToPickup float64   `json:"hours_to_pickup"`
	Policy        string    `json:"policy"`    // the policy as it stood, in words
	BilledTo      string    `json:"billed_to"` // partner_statement | card | none
	CreatedAt     time.Time `json:"created_at"`
}

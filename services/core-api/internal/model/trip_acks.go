package model

import "time"

// TripAck (DDPortugal DSP-07, 2026-12-21): an in-house chauffeur's confirmation that they have seen and taken
// a job. Recorded once per assignment; starting the trip counts as confirming it.
type TripAck struct {
	TenantID       string    `json:"tenant_id"`
	AssignmentID   string    `json:"assignment_id"`
	CrewMemberID   string    `json:"crew_member_id,omitempty"`
	AcknowledgedAt time.Time `json:"acknowledged_at"`
	Via            string    `json:"via"` // button | trip_started
}

package model

import "time"

// LiveryOSLink (2026-12-30): the business's own fleet on LiveryOS, set up when the business is approved.
// SealedKey is the fleet's partner key, encrypted; it never leaves core-api in clear.
type LiveryOSLink struct {
	TenantID  string    `json:"tenant_id"`
	FleetID   string    `json:"fleet_id"` // LiveryOS tenant label, e.g. ce_tejo_cars
	Market    string    `json:"market"`   // PT | NG
	KeyID     string    `json:"key_id"`
	SealedKey string    `json:"sealed_key,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

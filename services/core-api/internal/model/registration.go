package model

import "time"

// BusinessRegistration (2026-12-30): a business asking to join the platform ("Register your business"), or one the
// platform admin created directly. Status: email_pending -> awaiting_approval -> approved | rejected.
type BusinessRegistration struct {
	ID           string     `json:"id"`
	BusinessName string     `json:"business_name"`
	Country      string     `json:"country"`  // ISO 3166-1 alpha-2
	Currency     string     `json:"currency"` // ISO 4217
	TimeZone     string     `json:"time_zone"`
	OwnerName    string     `json:"owner_name"`
	Email        string     `json:"email"`
	Phone        string     `json:"phone,omitempty"`
	Website      string     `json:"website,omitempty"`
	FleetSize    int        `json:"fleet_size,omitempty"`
	Note         string     `json:"note,omitempty"` // what the business tells us about itself
	Status       string     `json:"status"`
	Source       string     `json:"source"` // self | platform
	TenantID     string     `json:"tenant_id,omitempty"`
	LoginStatus  string     `json:"login_status,omitempty"` // created | e-mail sent | why it failed
	// LiveryOSStatus: the business's own LiveryOS fleet, or why it is not connected (2026-12-30).
	LiveryOSStatus string `json:"liveryos_status,omitempty"`
	Reason       string     `json:"reason,omitempty"`       // why it was turned down
	CreatedAt    time.Time  `json:"created_at"`
	ConfirmedAt  *time.Time `json:"confirmed_at,omitempty"`
	DecidedAt    *time.Time `json:"decided_at,omitempty"`
}

const (
	RegEmailPending     = "email_pending"
	RegAwaitingApproval = "awaiting_approval"
	RegApproved         = "approved"
	RegRejected         = "rejected"
)

package model

import "time"

// DeviceToken is a tenant-scoped push notification token for a client.
type DeviceToken struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"tenant_id"`
	ClientID  string    `json:"client_id"`
	Token     string    `json:"token"`
	Platform  string    `json:"platform"` // ios | android | web
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

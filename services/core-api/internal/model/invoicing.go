package model

import "time"

// BillingDetails (DDPortugal FIN-07): who an invoice is made out to.
type BillingDetails struct {
	TenantID  string    `json:"tenant_id"`
	PartyID   string    `json:"party_id"` // a partner
	LegalName string    `json:"legal_name"`
	TaxID     string    `json:"tax_id"`  // NIF in Portugal
	Country   string    `json:"country"` // ISO code, e.g. PT
	Address   string    `json:"address,omitempty"`
	Postcode  string    `json:"postcode,omitempty"`
	City      string    `json:"city,omitempty"`
	Email     string    `json:"email,omitempty"` // where invoices go
	UpdatedAt time.Time `json:"updated_at"`
}

// InvoiceRef: the certified invoice made for a statement or a direct booking, by the invoicing software.
type InvoiceRef struct {
	TenantID   string    `json:"tenant_id"`
	DocKind    string    `json:"doc_kind"` // statement | booking
	DocID      string    `json:"doc_id"`
	Number     string    `json:"number"`   // e.g. "FT 2027/41"
	IssuedOn   string    `json:"issued_on"` // YYYY-MM-DD
	Provider   string    `json:"provider,omitempty"`
	URL        string    `json:"url,omitempty"`
	RecordedBy string    `json:"recorded_by,omitempty"`
	RecordedAt time.Time `json:"recorded_at"`
}

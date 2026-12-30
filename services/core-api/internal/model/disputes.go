package model

import "time"

// FolioDispute (DDPortugal FIN-06, 2026-12-30): the partner questions all or part of an issued statement.
// While a dispute is open the statement is marked disputed, the disputed amount is shown apart in the
// ageing report, and no payment reminders are sent. Resolving it records how and by whom.
type FolioDispute struct {
	ID          string    `json:"id"`
	AmountMinor int64     `json:"amount_minor"` // the part in question; 0 = the whole balance
	Reason      string    `json:"reason"`
	OpenedBy    string    `json:"opened_by"`
	OpenedAt    time.Time `json:"opened_at"`
	Resolution  string    `json:"resolution,omitempty"`
	ResolvedBy  string    `json:"resolved_by,omitempty"`
	ResolvedAt  time.Time `json:"resolved_at,omitzero"`
}

// Open reports whether the dispute is still open.
func (d FolioDispute) Open() bool { return d.ResolvedAt.IsZero() }

// OpenDispute returns the folio's open dispute, if any (one at a time).
func (f *Folio) OpenDispute() *FolioDispute {
	for i := range f.Disputes {
		if f.Disputes[i].Open() {
			return &f.Disputes[i]
		}
	}
	return nil
}

// DisputedMinor is the amount in question on the open dispute, never more than the balance.
func (f *Folio) DisputedMinor() int64 {
	d := f.OpenDispute()
	if d == nil {
		return 0
	}
	out := f.OutstandingMinor()
	if d.AmountMinor > 0 && d.AmountMinor < out {
		out = d.AmountMinor
	}
	return out
}

// BookingAmendment (DDPortugal BKG-03, 2026-12-30): one change to a confirmed booking.
type BookingAmendment struct {
	ID        string            `json:"id"`
	TenantID  string            `json:"tenant_id"`
	BookingID string            `json:"booking_id"`
	Actor     string            `json:"actor"`
	Reason    string            `json:"reason"`
	Changes   []AmendmentChange `json:"changes"`
	CreatedAt time.Time         `json:"created_at"`
}

// AmendmentChange is one field before and after.
type AmendmentChange struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

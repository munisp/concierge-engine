package partnerbridge

// Phase BF reverse seam: LiveryOS -> CE action events.
//
// The projection thread (booking.created, trip.*, invoice.paid,
// affiliate.statement_ready) folds FACTS about bookings CE farmed in.
// These two topics are different: they ask CE to ACT on something that
// happened on the supply side.
//
//	incident.reported      a lost & found / incident case on a LiveryOS
//	                       ride -> CE opens a triaged case (client_id
//	                       empty: the LO customer is not a CE client —
//	                       PII fence), idempotency key = event id.
//	partnerlead.submitted  a supply-fleet application -> CE lead capture
//	                       with kind=partner (lands in the PENDING
//	                       vetting queue), source=liveryos,
//	                       basis=self_reported, idempotency key = event
//	                       id.
//
// Both hooks are idempotent BY CONSTRUCTION (the LiveryOS outbox
// delivers at-least-once; event ids are deterministic on the business
// key), so the hook layer only needs the domain services' existing
// idempotency — no new dedupe state here.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"concierge-engine/services/core-api/internal/httpx"
)

// IncidentPayload is the LiveryOS incident.reported payload
// (livery_core.adapters.events.incident_reported — keep in lockstep;
// the contract pack pins the envelope).
type IncidentPayload struct {
	CaseID      string `json:"case_id"`
	Ride        string `json:"ride"`
	BookingID   string `json:"booking_id"`
	Reporter    string `json:"reporter"` // driver | passenger
	Status      string `json:"status"`   // LOST | FOUND
	Description string `json:"description"`
}

// PartnerLeadPayload mirrors livery_core.adapters.events.partnerlead_submitted.
type PartnerLeadPayload struct {
	ApplicationID string `json:"application_id"`
	FleetName     string `json:"fleet_name"`
	ContactName   string `json:"contact_name"`
	Phone         string `json:"phone"`
	Email         string `json:"email"`
	Market        string `json:"market"`
	FleetSize     int    `json:"fleet_size"`
	Notes         string `json:"notes"`
}

// IncidentHook opens (or idempotently re-opens) the CE case for one
// supply-side incident. Implementations must be idempotent on eventID.
type IncidentHook func(ctx context.Context, tenantID string, pl IncidentPayload, eventID string) error

// PartnerLeadHook captures (or absorbs) one supply-fleet application as
// a partner lead. Implementations must be idempotent on eventID.
type PartnerLeadHook func(ctx context.Context, tenantID string, pl PartnerLeadPayload, eventID string) error

// errActionHookUnwired is reported as projection_refused (422): the
// event is authentic and well-formed but CE has no handler wired —
// dead-letter loudly, never silently drop an incident or a partner.
var errActionHookUnwired = errors.New("partnerbridge: action hook unwired")

// handleAction routes one verified action event to its hook. Returns
// (handled=true) for action topics so the caller skips the projector.
// Hook errors propagate as-is; domain validation errors (httpx.ErrValidation)
// mean the payload can never succeed on retry — the handler maps those
// to 400, everything else to 500 (retryable: the outbox backs off and
// the idempotent hook absorbs the redelivery).
func handleAction(ev *Event, incident IncidentHook, lead PartnerLeadHook) (bool, error) {
	switch ev.Type {
	case "incident.reported":
		if incident == nil {
			return true, errActionHookUnwired
		}
		var pl IncidentPayload
		if err := json.Unmarshal(ev.Payload, &pl); err != nil {
			return true, fmt.Errorf("%w: incident payload: %v", httpx.ErrValidation, err)
		}
		if pl.CaseID == "" || pl.Description == "" {
			return true, fmt.Errorf("%w: incident payload needs case_id and description", httpx.ErrValidation)
		}
		return true, incident(context.Background(), ev.Tenant, pl, ev.EventID)
	case "partnerlead.submitted":
		if lead == nil {
			return true, errActionHookUnwired
		}
		var pl PartnerLeadPayload
		if err := json.Unmarshal(ev.Payload, &pl); err != nil {
			return true, fmt.Errorf("%w: partner lead payload: %v", httpx.ErrValidation, err)
		}
		if pl.ApplicationID == "" || pl.FleetName == "" || pl.ContactName == "" {
			return true, fmt.Errorf("%w: partner lead payload needs application_id, fleet_name and contact_name", httpx.ErrValidation)
		}
		return true, lead(context.Background(), ev.Tenant, pl, ev.EventID)
	}
	return false, nil
}

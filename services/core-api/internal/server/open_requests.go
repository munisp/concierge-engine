package server

// Open requests: the staff queue for trips that are priced (or waiting for a
// price) but not booked yet.
//
//	GET /v1/requests/open?limit=   requests not booked yet (CAPTURING, QUOTING, NEGOTIATING,
//	                               AWAITING_PAYMENT), newest first
//
// Before this, a guest who booked on a business website got a reference and
// "We send a secure payment link when we confirm", but no screen listed the
// request, so nobody sent the link (audit BUG-01). The dispatch board shows
// this list; staff send the payment link from it (POST /v1/payments/links),
// price an unpriced one (POST /v1/requests/{id}/quote) or close a stale one
// (POST /v1/requests/{id}/transition to CANCELLED). Unpriced requests used to
// sit in CAPTURING forever with no one seeing them (audit BUG-14).

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

type openRequest struct {
	RequestID  string    `json:"request_id"`
	State      string    `json:"state"`
	Origin     string    `json:"origin"` // website | partner | staff | chat
	SourceKind string    `json:"source_kind,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	ClientID   string    `json:"client_id"`
	ClientName string    `json:"client_name,omitempty"`
	Phone      string    `json:"phone,omitempty"`
	Email      string    `json:"email,omitempty"`
	Pickup     string    `json:"pickup_address,omitempty"`
	Dropoff    string    `json:"dropoff_address,omitempty"`
	PickupAt   int64     `json:"pickup_at,omitempty"`
	Passengers int       `json:"passengers,omitempty"`
	QuoteID    string    `json:"quote_id,omitempty"`
	TotalMinor int64     `json:"total_minor,omitempty"`
	Currency   string    `json:"currency,omitempty"`
	ExpiresAt  time.Time `json:"quote_expires_at,omitempty"`
	// SharedContactName: the form's phone or e-mail is already on file for
	// this other client (audit BUG-04); staff check before sending a link.
	SharedContactName string `json:"shared_contact_name,omitempty"`
	SharedContactID   string `json:"shared_contact_client_id,omitempty"`
}

func (h *handlers) registerOpenRequests(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/requests/open", h.listOpenRequests)
}

func (h *handlers) listOpenRequests(w http.ResponseWriter, r *http.Request) {
	ctx, tid := r.Context(), tenantOf(r)
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			httpx.WriteError(w, httpx.ErrValidation)
			return
		}
		limit = min(n, 200)
	}
	reqs, err := h.svc.Store.Requests().InStates(ctx, tid,
		[]model.RequestState{model.StateCapturing, model.StateQuoting, model.StateNegotiating, model.StateAwaitingPayment}, limit)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ids := make([]string, len(reqs))
	for i, sr := range reqs {
		ids[i] = sr.ID
	}
	latest := map[string]model.Quote{}
	if len(ids) > 0 {
		quotes, err := h.svc.Store.Quotes().ForRequests(ctx, tid, ids)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		for _, q := range quotes {
			if cur, ok := latest[q.RequestID]; !ok || q.Version > cur.Version {
				latest[q.RequestID] = q
			}
		}
	}
	clients := map[string]*model.Client{}
	out := make([]openRequest, 0, len(reqs))
	for _, sr := range reqs {
		row := openRequest{
			RequestID: sr.ID, State: string(sr.State), SourceKind: sr.SourceKind,
			CreatedAt: sr.CreatedAt, ClientID: sr.ClientID, Origin: requestOrigin(sr),
		}
		if len(sr.Items) > 0 {
			it := sr.Items[0]
			row.Pickup, row.Dropoff, row.PickupAt, row.Passengers = it.PickupAddress, it.DropoffAddress, it.PickupAt, it.Passengers
			row.SharedContactName, row.SharedContactID = it.Attributes["shared_contact_name"], it.Attributes["shared_contact_client_id"]
		}
		if q, ok := latest[sr.ID]; ok {
			row.QuoteID, row.TotalMinor, row.Currency, row.ExpiresAt = q.ID, q.TotalMinor, q.Currency, q.ExpiresAt
		}
		c, seen := clients[sr.ClientID]
		if !seen && sr.ClientID != "" {
			c, _ = h.svc.Store.Clients().Get(ctx, tid, sr.ClientID)
			clients[sr.ClientID] = c
		}
		if c != nil {
			row.ClientName, row.Phone, row.Email = c.FullName, c.Phone, c.Email
		}
		out = append(out, row)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// requestOrigin names where a request came from, for the staff queue.
func requestOrigin(sr model.ServiceRequest) string {
	switch {
	case sr.SourcePartnerID != "":
		return "partner"
	case strings.HasPrefix(sr.IdempotencyKey, "site:"):
		return "website"
	case sr.ConversationID != "":
		return "chat"
	default:
		return "staff"
	}
}

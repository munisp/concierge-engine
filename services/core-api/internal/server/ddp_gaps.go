package server

// DDPortugal gaps (2026-12-30).
//
//	POST /v1/folios/{id}/dispute           {amount_minor, reason}   FIN-06
//	POST /v1/folios/{id}/dispute/resolve   {resolution}
//	POST /v1/bookings/{id}/amend           {fields…, reason}        BKG-03
//	GET  /v1/bookings/{id}/amendments

import (
	"net/http"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/tenantctx"
)

func (h *handlers) registerDDPGaps(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/folios/{id}/dispute", h.folioDisputeOpen)
	mux.HandleFunc("POST /v1/folios/{id}/dispute/resolve", h.folioDisputeResolve)
	mux.HandleFunc("POST /v1/bookings/{id}/amend", h.bookingAmend)
	mux.HandleFunc("GET /v1/bookings/{id}/amendments", h.bookingAmendments)
}

func (h *handlers) bookingAmend(w http.ResponseWriter, r *http.Request) {
	var in domain.BookingChange
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.Booking.AmendBooking(r.Context(), tenantOf(r), r.PathValue("id"), tenantctx.Actor(r.Context()), in)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) bookingAmendments(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.Booking.Amendments(r.Context(), tenantOf(r), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

func (h *handlers) folioDisputeOpen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AmountMinor int64  `json:"amount_minor"`
		Reason      string `json:"reason"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	f, err := h.svc.Folios.OpenDispute(r.Context(), tenantOf(r), r.PathValue("id"), tenantctx.Actor(r.Context()), in.AmountMinor, in.Reason)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, f)
}

func (h *handlers) folioDisputeResolve(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Resolution string `json:"resolution"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	f, err := h.svc.Folios.ResolveDispute(r.Context(), tenantOf(r), r.PathValue("id"), tenantctx.Actor(r.Context()), in.Resolution)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, f)
}

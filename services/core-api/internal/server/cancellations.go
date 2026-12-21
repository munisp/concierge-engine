package server

// DDPortugal BKG-08: cancellation and no-show charges.
//
//	GET /v1/cancellations                  newest first
//	GET /v1/bookings/{id}/cancellation     one booking's charge (404 when none)

import (
	"net/http"

	"concierge-engine/services/core-api/internal/httpx"
)

func (h *handlers) registerCancellations(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/cancellations", h.cancellationList)
	mux.HandleFunc("GET /v1/bookings/{id}/cancellation", h.cancellationGet)
}

func (h *handlers) cancellationList(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Cancellations.List(r.Context(), tenantOf(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *handlers) cancellationGet(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.Cancellations.Get(r.Context(), tenantOf(r), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

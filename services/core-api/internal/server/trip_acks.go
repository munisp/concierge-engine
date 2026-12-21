package server

// DDPortugal DSP-07: in-house chauffeur acknowledgement.
//
//	POST /v1/trips/{token}/acknowledge     the chauffeur confirms the job (trip link, no sign-in)
//	GET  /v1/dispatch/unacknowledged       jobs still waiting for their chauffeur, overdue first

import (
	"net/http"

	"concierge-engine/services/core-api/internal/httpx"
)

func (h *handlers) registerTripAcks(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/trips/{token}/acknowledge", h.tripAcknowledge)
	mux.HandleFunc("GET /v1/dispatch/unacknowledged", h.dispatchUnacknowledged)
}

func (h *handlers) tripAcknowledge(w http.ResponseWriter, r *http.Request) {
	a, err := h.svc.Trips.Acknowledge(r.Context(), r.PathValue("token"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a)
}

func (h *handlers) dispatchUnacknowledged(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Dispatch.Unacknowledged(r.Context(), tenantOf(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

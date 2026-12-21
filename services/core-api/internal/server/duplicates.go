package server

// DDPortugal CHN-04: GET /v1/requests/duplicates — live requests of one client that look like the same trip.

import (
	"net/http"

	"concierge-engine/services/core-api/internal/httpx"
)

func (h *handlers) registerDuplicates(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/requests/duplicates", h.requestDuplicates)
}

func (h *handlers) requestDuplicates(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Booking.Duplicates(r.Context(), tenantOf(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

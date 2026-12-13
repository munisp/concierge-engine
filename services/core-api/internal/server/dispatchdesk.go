package server

// Dispatch desk + sandbox payment.
//
//	GET  /v1/bookings                        bookings with trip details and assignment (dispatch desk)
//	POST /v1/payments/sandbox/{id}/capture   pay a SANDBOX payment link (test money only)
//
// Sandbox capture exists because sandbox links point at a placeholder page
// nobody can pay: it does exactly what a PSP's capture webhook does
// (payment captured, ledger settled, booking confirmed) and is refused for
// any intent on a real PSP.

import (
	"fmt"
	"net/http"

	"concierge-engine/services/core-api/internal/httpx"
)

func (h *handlers) registerDispatchDesk(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/bookings", h.listBookings)
	mux.HandleFunc("POST /v1/payments/sandbox/{id}/capture", h.sandboxCapture)
}

func (h *handlers) listBookings(w http.ResponseWriter, r *http.Request) {
	rows, err := h.svc.Dispatch.Bookings(r.Context(), tenantOf(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rows)
}

func (h *handlers) sandboxCapture(w http.ResponseWriter, r *http.Request) {
	tid, id := tenantOf(r), r.PathValue("id")
	intent, err := h.svc.Payments.GetIntent(r.Context(), tid, id)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if intent.PSP != "sandbox" {
		httpx.WriteError(w, fmt.Errorf("%w: only sandbox payments can be paid here", httpx.ErrForbidden))
		return
	}
	if intent.State != "CAPTURED" {
		if err := h.svc.Payments.HandlePSPWebhook(r.Context(), tid, id, "payment.captured", "sandbox:"+id); err != nil {
			httpx.WriteError(w, err)
			return
		}
	}
	out := map[string]any{"intent_id": id, "state": "CAPTURED"}
	if bookings, err := h.svc.Store.Bookings().List(r.Context(), tid); err == nil {
		for _, b := range bookings {
			if b.QuoteID == intent.QuoteID {
				out["booking_id"] = b.ID
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

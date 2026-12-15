package server

// Dispatch desk + sandbox payment.
//
//	GET  /v1/bookings?limit=&offset=         newest bookings with trip details and assignment (dispatch desk);
//	                                         200 by default, at most 1000; X-Total-Count gives the total
//	POST /v1/payments/sandbox/{id}/capture   pay a SANDBOX payment link (test money only)
//
// Sandbox capture exists because sandbox links point at a placeholder page
// nobody can pay: it does exactly what a PSP's capture webhook does
// (payment captured, ledger settled, booking confirmed) and is refused for
// any intent on a real PSP.

import (
	"fmt"
	"net/http"
	"strconv"

	"concierge-engine/services/core-api/internal/httpx"
)

func (h *handlers) registerDispatchDesk(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/bookings", h.listBookings)
	mux.HandleFunc("POST /v1/payments/sandbox/{id}/capture", h.sandboxCapture)
}

func (h *handlers) listBookings(w http.ResponseWriter, r *http.Request) {
	limit, offset := 0, 0
	for name, dst := range map[string]*int{"limit": &limit, "offset": &offset} {
		if v := r.URL.Query().Get(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 100000 {
				httpx.WriteError(w, fmt.Errorf("%w: %s must be a whole number from 0", httpx.ErrValidation, name))
				return
			}
			*dst = n
		}
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, total, err := h.svc.Dispatch.Bookings(r.Context(), tenantOf(r), limit, offset)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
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

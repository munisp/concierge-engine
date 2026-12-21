package server

// DDPortugal FIN-09: reasons on price changes. The console sends the reason in the X-Change-Reason header
// (URL-encoded, so accents survive) on the calls that change a price or refund.
//
//	GET /v1/price-changes    recent price changes and refunds with who, before, after and why

import (
	"net/http"
	"net/url"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/tenantctx"
)

func (h *handlers) registerPriceChanges(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/price-changes", h.priceChanges)
}

func changeReason(r *http.Request) string {
	raw := r.Header.Get("X-Change-Reason")
	if v, err := url.QueryUnescape(raw); err == nil {
		return v
	}
	return raw
}

// checkReason writes the 422 itself; false = stop.
func (h *handlers) checkReason(w http.ResponseWriter, r *http.Request) (string, bool) {
	reason := changeReason(r)
	if err := h.svc.CheckChangeReason(r.Context(), tenantOf(r), reason); err != nil {
		httpx.WriteError(w, err)
		return "", false
	}
	return reason, true
}

func (h *handlers) logPrice(r *http.Request, kind, resource, id, reason string, before, after any) {
	h.svc.LogPriceChange(r.Context(), tenantOf(r), tenantctx.Actor(r.Context()), kind, resource, id, reason, before, after)
}

func actorOf(r *http.Request) string { return tenantctx.Actor(r.Context()) }

func (h *handlers) priceChanges(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.PriceChanges(r.Context(), tenantOf(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

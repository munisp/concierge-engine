package server

// DDPortugal Release 2 (2026-12-21): costs, extras, contribution and partner desk limits.
//
//	GET|PUT /v1/profit-settings              the formula: cost kinds, extras and their prices, chauffeur share, overhead (owner)
//	GET|PUT /v1/desk-limits                  PRT-05: notice and allowed services per partner desk
//	GET|POST /v1/bookings/{id}/money         costs and extras on one booking
//	DELETE /v1/bookings/{id}/money/{entry}
//	GET /v1/bookings/{id}/profit             contribution for one booking (owner)
//	GET /v1/profit/bookings?from=&to=        every booking with a pick-up in the period (owner)
//	GET /v1/profit/report?group=&from=&to=   by channel, partner, vehicle, chauffeur or service (owner)

import (
	"net/http"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/tenantctx"
)

func (h *handlers) registerProfit(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/profit-settings", h.profitSettingsGet)
	mux.HandleFunc("PUT /v1/profit-settings", h.profitSettingsPut)
	mux.HandleFunc("GET /v1/desk-limits", h.deskLimitsGet)
	mux.HandleFunc("PUT /v1/desk-limits", h.deskLimitsPut)
	mux.HandleFunc("GET /v1/bookings/{id}/money", h.moneyList)
	mux.HandleFunc("POST /v1/bookings/{id}/money", h.moneyAdd)
	mux.HandleFunc("DELETE /v1/bookings/{id}/money/{entry}", h.moneyDelete)
	mux.HandleFunc("GET /v1/bookings/{id}/profit", h.bookingProfit)
	mux.HandleFunc("GET /v1/profit/bookings", h.profitBookings)
	mux.HandleFunc("GET /v1/profit/report", h.profitReport)
}

func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (h *handlers) profitSettingsGet(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Profit.Settings(r.Context(), tenantOf(r))
	reply(w, out, err)
}

func (h *handlers) profitSettingsPut(w http.ResponseWriter, r *http.Request) {
	reason, ok := h.checkReason(w, r)
	if !ok {
		return
	}
	var in model.ProfitSettings
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	in.TenantID = tenantOf(r)
	before, _ := h.svc.Profit.Settings(r.Context(), in.TenantID)
	out, err := h.svc.Profit.PutSettings(r.Context(), &in)
	if err == nil {
		h.svc.LogPriceChange(r.Context(), in.TenantID, tenantctx.Actor(r.Context()), "extras", "profit_settings", in.TenantID,
			reason, before.ExtraRates, out.ExtraRates)
	}
	reply(w, out, err)
}

func (h *handlers) deskLimitsGet(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Profit.DeskLimits(r.Context(), tenantOf(r))
	reply(w, out, err)
}

func (h *handlers) deskLimitsPut(w http.ResponseWriter, r *http.Request) {
	var in model.DeskLimits
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	in.TenantID = tenantOf(r)
	out, err := h.svc.Profit.PutDeskLimits(r.Context(), &in)
	reply(w, out, err)
}

func (h *handlers) moneyList(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Profit.Entries(r.Context(), tenantOf(r), r.PathValue("id"))
	reply(w, out, err)
}

func (h *handlers) moneyAdd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Side        string  `json:"side"`
		Category    string  `json:"category"`
		Quantity    float64 `json:"quantity"`
		AmountMinor int64   `json:"amount_minor"`
		Note        string  `json:"note"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.Profit.AddEntry(r.Context(), tenantOf(r), r.PathValue("id"), tenantctx.Actor(r.Context()),
		model.MoneyEntry{Side: in.Side, Category: in.Category, Quantity: in.Quantity, AmountMinor: in.AmountMinor, Note: in.Note})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *handlers) moneyDelete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Profit.DeleteEntry(r.Context(), tenantOf(r), r.PathValue("id"), r.PathValue("entry")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) bookingProfit(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Profit.ForBooking(r.Context(), tenantOf(r), r.PathValue("id"))
	reply(w, out, err)
}

// period reads from/to (YYYY-MM-DD, UTC; to is inclusive). Default: the last 30 days.
func period(r *http.Request) (time.Time, time.Time, error) {
	now := time.Now().UTC()
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	from := to.AddDate(0, 0, -30)
	if v := r.URL.Query().Get("from"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return from, to, httpx.ErrValidation
		}
		from = t
	}
	if v := r.URL.Query().Get("to"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return from, to, httpx.ErrValidation
		}
		to = t.AddDate(0, 0, 1)
	}
	return from, to, nil
}

func (h *handlers) profitBookings(w http.ResponseWriter, r *http.Request) {
	from, to, err := period(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.Profit.Bookings(r.Context(), tenantOf(r), from, to)
	reply(w, out, err)
}

func (h *handlers) profitReport(w http.ResponseWriter, r *http.Request) {
	from, to, err := period(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.Profit.Report(r.Context(), tenantOf(r), r.URL.Query().Get("group"), from, to)
	reply(w, out, err)
}

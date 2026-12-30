package server

// DDPortugal CON-01..04 (2026-12-30).
//
//	GET  /v1/suppliers                        suppliers with terms
//	GET  /v1/suppliers/{id}/terms             PUT to save
//	GET  /v1/experiences                      POST to add, PUT /v1/experiences/{id} to change
//	GET  /v1/experiences/{id}/slots?date=     start times that day, places left
//	GET  /v1/bookings/{id}/addons             added experiences + what can go with the booking
//	POST /v1/bookings/{id}/addons             {experience_id, slot_at, guests}
//	DELETE /v1/bookings/{id}/addons/{aid}
//	GET  /v1/reports/experiences?from=&to=    revenue, cost and margin per experience and supplier

import (
	"net/http"
	"time"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/tenantctx"
)

func (h *handlers) registerExperiences(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/suppliers", h.suppliersList)
	mux.HandleFunc("GET /v1/suppliers/{id}/terms", h.supplierTermsGet)
	mux.HandleFunc("PUT /v1/suppliers/{id}/terms", h.supplierTermsPut)
	mux.HandleFunc("GET /v1/experiences", h.experiencesList)
	mux.HandleFunc("POST /v1/experiences", h.experienceSave)
	mux.HandleFunc("PUT /v1/experiences/{id}", h.experienceSave)
	mux.HandleFunc("GET /v1/experiences/{id}/slots", h.experienceSlots)
	mux.HandleFunc("GET /v1/bookings/{id}/addons", h.bookingAddons)
	mux.HandleFunc("POST /v1/bookings/{id}/addons", h.bookingAddonAdd)
	mux.HandleFunc("DELETE /v1/bookings/{id}/addons/{aid}", h.bookingAddonRemove)
	mux.HandleFunc("GET /v1/reports/experiences", h.experienceReport)
}

func replyCode(w http.ResponseWriter, code int, v any, err error) {
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, code, v)
}

func (h *handlers) suppliersList(w http.ResponseWriter, r *http.Request) {
	l, err := h.svc.Experiences.Suppliers(r.Context(), tenantOf(r))
	replyCode(w, http.StatusOK, l, err)
}

func (h *handlers) supplierTermsGet(w http.ResponseWriter, r *http.Request) {
	t, err := h.svc.Experiences.Terms(r.Context(), tenantOf(r), r.PathValue("id"))
	replyCode(w, http.StatusOK, t, err)
}

func (h *handlers) supplierTermsPut(w http.ResponseWriter, r *http.Request) {
	var in model.SupplierTerms
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	in.PartnerID = r.PathValue("id")
	t, err := h.svc.Experiences.PutTerms(r.Context(), tenantOf(r), tenantctx.Actor(r.Context()), in)
	replyCode(w, http.StatusOK, t, err)
}

func (h *handlers) experiencesList(w http.ResponseWriter, r *http.Request) {
	l, err := h.svc.Experiences.List(r.Context(), tenantOf(r))
	replyCode(w, http.StatusOK, l, err)
}

func (h *handlers) experienceSave(w http.ResponseWriter, r *http.Request) {
	var in model.Experience
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	code := http.StatusCreated
	in.ID = ""
	if id := r.PathValue("id"); id != "" {
		in.ID, code = id, http.StatusOK
	}
	e, err := h.svc.Experiences.Save(r.Context(), tenantOf(r), tenantctx.Actor(r.Context()), in)
	replyCode(w, code, e, err)
}

func (h *handlers) experienceSlots(w http.ResponseWriter, r *http.Request) {
	l, err := h.svc.Experiences.Availability(r.Context(), tenantOf(r), r.PathValue("id"), r.URL.Query().Get("date"))
	replyCode(w, http.StatusOK, l, err)
}

func (h *handlers) bookingAddons(w http.ResponseWriter, r *http.Request) {
	a, err := h.svc.Experiences.Addons(r.Context(), tenantOf(r), r.PathValue("id"))
	replyCode(w, http.StatusOK, a, err)
}

func (h *handlers) bookingAddonAdd(w http.ResponseWriter, r *http.Request) {
	var in domain.AddonInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	eb, err := h.svc.Experiences.AddToBooking(r.Context(), tenantOf(r), r.PathValue("id"), tenantctx.Actor(r.Context()), in)
	replyCode(w, http.StatusCreated, eb, err)
}

func (h *handlers) bookingAddonRemove(w http.ResponseWriter, r *http.Request) {
	eb, err := h.svc.Experiences.RemoveFromBooking(r.Context(), tenantOf(r), r.PathValue("id"), r.PathValue("aid"), tenantctx.Actor(r.Context()))
	replyCode(w, http.StatusOK, eb, err)
}

func (h *handlers) experienceReport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	to := time.Now()
	from := to.AddDate(0, 0, -30)
	if t, err := time.Parse("2006-01-02", q.Get("from")); err == nil {
		from = t
	}
	if t, err := time.Parse("2006-01-02", q.Get("to")); err == nil {
		to = t.Add(24 * time.Hour)
	}
	rep, err := h.svc.Experiences.Report(r.Context(), tenantOf(r), from, to)
	replyCode(w, http.StatusOK, rep, err)
}

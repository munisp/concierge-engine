package server

// DDPortugal FLTAPI-03 (2026-12-22).
//
//	GET|PUT /v1/flight-rules                 pick-up time after landing, extras, airport rules, limits, auto-follow
//	POST /v1/bookings/{id}/follow-flight     follow the booking's flight now ({"origin":"LHR"} optional)
//	GET /v1/flights/attention                cancelled flights and long delays on upcoming jobs

import (
	"net/http"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (h *handlers) registerFlights(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/flight-rules", h.flightRulesGet)
	mux.HandleFunc("PUT /v1/flight-rules", h.flightRulesPut)
	mux.HandleFunc("POST /v1/bookings/{id}/follow-flight", h.followFlight)
	mux.HandleFunc("GET /v1/flights/attention", h.flightAttention)
	mux.HandleFunc("GET /v1/flights/followed", h.flightsFollowed) // DDPortugal FLTAPI-04
}

func (h *handlers) flightRulesGet(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Journeys.Rules(r.Context(), tenantOf(r))
	reply(w, out, err)
}

func (h *handlers) flightRulesPut(w http.ResponseWriter, r *http.Request) {
	var in model.FlightRules
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	in.TenantID = tenantOf(r)
	out, err := h.svc.Journeys.PutRules(r.Context(), &in)
	reply(w, out, err)
}

func (h *handlers) followFlight(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Origin string `json:"origin"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	leg, err := h.svc.Journeys.FollowBooking(r.Context(), tenantOf(r), r.PathValue("id"), in.Origin)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if leg == nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"already_following": true})
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, leg)
}

func (h *handlers) flightAttention(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Journeys.Attention(r.Context(), tenantOf(r))
	reply(w, out, err)
}

func (h *handlers) flightsFollowed(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Journeys.Followed(r.Context(), tenantOf(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

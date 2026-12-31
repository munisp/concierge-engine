package server

// Switch a car or chauffeur off and on, or remove one (2026-12-31).
//
//	PUT    /v1/dispatch/fleet/{id}/active   {"active": false}
//	PUT    /v1/dispatch/crew/{id}/active    {"active": true}
//	DELETE /v1/dispatch/fleet/{id}          409 when it has trips on record (switch it off instead)
//	DELETE /v1/dispatch/crew/{id}

import (
	"net/http"

	"concierge-engine/services/core-api/internal/httpx"
)

func (h *handlers) registerFleetLifecycle(mux *http.ServeMux) {
	mux.HandleFunc("PUT /v1/dispatch/fleet/{id}/active", h.fleetActive)
	mux.HandleFunc("PUT /v1/dispatch/crew/{id}/active", h.crewActive)
	mux.HandleFunc("DELETE /v1/dispatch/fleet/{id}", h.fleetDelete)
	mux.HandleFunc("DELETE /v1/dispatch/crew/{id}", h.crewDelete)
}

func decodeActive(w http.ResponseWriter, r *http.Request) (bool, bool) {
	var in struct {
		Active *bool `json:"active"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return false, false
	}
	if in.Active == nil {
		httpx.WriteError(w, httpx.ErrValidation)
		return false, false
	}
	return *in.Active, true
}

func (h *handlers) fleetActive(w http.ResponseWriter, r *http.Request) {
	active, ok := decodeActive(w, r)
	if !ok {
		return
	}
	f, err := h.svc.Dispatch.SetFleetActive(r.Context(), tenantOf(r), actorOf(r), r.PathValue("id"), active)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, f)
}

func (h *handlers) crewActive(w http.ResponseWriter, r *http.Request) {
	active, ok := decodeActive(w, r)
	if !ok {
		return
	}
	c, err := h.svc.Dispatch.SetCrewActive(r.Context(), tenantOf(r), actorOf(r), r.PathValue("id"), active)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (h *handlers) fleetDelete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Dispatch.DeleteFleetResource(r.Context(), tenantOf(r), actorOf(r), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) crewDelete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Dispatch.DeleteCrewMember(r.Context(), tenantOf(r), actorOf(r), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

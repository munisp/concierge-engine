package server

import (
	"net/http"

	"concierge-engine/services/core-api/internal/httpx"
)

func (h *handlers) registerDevices(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/clients/{id}/devices", h.registerDevice)
	mux.HandleFunc("GET /v1/clients/{id}/devices", h.listDevices)
	mux.HandleFunc("DELETE /v1/clients/{id}/devices/{device_id}", h.deleteDevice)
}

func (h *handlers) registerDevice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token    string `json:"token"`
		Platform string `json:"platform"`
	}
	if err := httpx.Decode(r, &body); err != nil || body.Token == "" {
		httpx.WriteError(w, httpx.ErrValidation)
		return
	}
	d, err := h.svc.Devices.RegisterToken(r.Context(), tenantOf(r), r.PathValue("id"), body.Token, body.Platform)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, d)
}

func (h *handlers) listDevices(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.Devices.TokensForClient(r.Context(), tenantOf(r), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

func (h *handlers) deleteDevice(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Devices.DeleteToken(r.Context(), tenantOf(r), r.PathValue("device_id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

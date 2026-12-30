package server

// DDPortugal, the rows that were partly done (2026-12-30):
//
//	GET  /v1/kpi/capture?months=6          share of bookings captured in the platform, per month (KPI-01)
//	GET  /v1/kpi-settings                  baseline, target and bookings handled outside the platform
//	PUT  /v1/kpi-settings                  (owner)
//	GET  /v1/privacy-notice                the business's own privacy notice for its website (NFR-03)
//	PUT  /v1/privacy-notice                (owner)
//	GET  /v1/integrations/health           every connected service now, with what to do by hand (NFR-10)
//	GET  /v1/integrations/fallbacks        the manual procedures
//	PUT  /v1/integrations/fallbacks        (owner)
//	POST /v1/folios/invoice-issue          issue the certified invoice in InvoiceXpress and record it (FIN-07)

import (
	"net/http"
	"strconv"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/tenantctx"
)

func (h *handlers) registerDDPWave5(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/kpi/capture", func(w http.ResponseWriter, r *http.Request) {
		months, _ := strconv.Atoi(r.URL.Query().Get("months"))
		out, err := h.svc.KPICaptureReport(r.Context(), tenantOf(r), months)
		writeOr(w, out, err)
	})
	mux.HandleFunc("GET /v1/kpi-settings", func(w http.ResponseWriter, r *http.Request) {
		out, err := h.svc.KPISettingsGet(r.Context(), tenantOf(r))
		writeOr(w, out, err)
	})
	mux.HandleFunc("PUT /v1/kpi-settings", func(w http.ResponseWriter, r *http.Request) {
		var in domain.KPISettings
		if err := httpx.Decode(r, &in); err != nil {
			httpx.WriteError(w, err)
			return
		}
		out, err := h.svc.KPISettingsPut(r.Context(), tenantOf(r), tenantctx.Actor(r.Context()), &in)
		writeOr(w, out, err)
	})
	mux.HandleFunc("GET /v1/privacy-notice", func(w http.ResponseWriter, r *http.Request) {
		out, err := h.svc.PrivacyNoticeGet(r.Context(), tenantOf(r))
		writeOr(w, out, err)
	})
	mux.HandleFunc("PUT /v1/privacy-notice", func(w http.ResponseWriter, r *http.Request) {
		var in domain.PrivacyNotice
		if err := httpx.Decode(r, &in); err != nil {
			httpx.WriteError(w, err)
			return
		}
		out, err := h.svc.PrivacyNoticePut(r.Context(), tenantOf(r), tenantctx.Actor(r.Context()), &in)
		writeOr(w, out, err)
	})
	mux.HandleFunc("GET /v1/integrations/health", func(w http.ResponseWriter, r *http.Request) {
		out, err := h.svc.IntegrationHealth(r.Context(), tenantOf(r))
		writeOr(w, out, err)
	})
	mux.HandleFunc("GET /v1/integrations/fallbacks", func(w http.ResponseWriter, r *http.Request) {
		out, err := h.svc.FallbacksGet(r.Context(), tenantOf(r))
		writeOr(w, out, err)
	})
	mux.HandleFunc("PUT /v1/integrations/fallbacks", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		if err := httpx.Decode(r, &in); err != nil {
			httpx.WriteError(w, err)
			return
		}
		if err := h.svc.FallbacksPut(r.Context(), tenantOf(r), tenantctx.Actor(r.Context()), in); err != nil {
			httpx.WriteError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /v1/folios/invoice-issue", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Period string `json:"period"`
			Kind   string `json:"kind"`
			DocID  string `json:"doc_id"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			httpx.WriteError(w, err)
			return
		}
		out, err := h.svc.Invoicing.IssueCertified(r.Context(), tenantOf(r), tenantctx.Actor(r.Context()), in.Period, in.Kind, in.DocID)
		writeOr(w, out, err)
	})
}

func writeOr(w http.ResponseWriter, v any, err error) {
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

package server

// DDPortugal INC-01..04 (2026-12-22): partner growth incentives.
//
//	GET|PUT /v1/incentive-settings              period, baseline rule, minimum baseline, tiers
//	GET|PUT|DELETE /v1/partner-targets          ?period= ; DELETE ?partner_id=&period=
//	GET /v1/incentives/report?period=           revenue, baseline, growth, tier, credit per partner
//	GET|POST /v1/incentives/awards              POST {partner_id, period, currency}
//	POST /v1/incentives/awards/{id}/apply       retry a pending credit note

import (
	"net/http"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (h *handlers) registerIncentives(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/incentive-settings", func(w http.ResponseWriter, r *http.Request) {
		out, err := h.svc.Incentives.Settings(r.Context(), tenantOf(r))
		reply(w, out, err)
	})
	mux.HandleFunc("PUT /v1/incentive-settings", func(w http.ResponseWriter, r *http.Request) {
		var in model.IncentiveSettings
		if err := httpx.Decode(r, &in); err != nil {
			httpx.WriteError(w, err)
			return
		}
		in.TenantID = tenantOf(r)
		out, err := h.svc.Incentives.PutSettings(r.Context(), &in)
		reply(w, out, err)
	})
	mux.HandleFunc("GET /v1/partner-targets", func(w http.ResponseWriter, r *http.Request) {
		out, err := h.svc.Incentives.Targets(r.Context(), tenantOf(r), r.URL.Query().Get("period"))
		reply(w, out, err)
	})
	mux.HandleFunc("PUT /v1/partner-targets", func(w http.ResponseWriter, r *http.Request) {
		var in model.PartnerTarget
		if err := httpx.Decode(r, &in); err != nil {
			httpx.WriteError(w, err)
			return
		}
		in.TenantID = tenantOf(r)
		out, err := h.svc.Incentives.PutTarget(r.Context(), &in)
		reply(w, out, err)
	})
	mux.HandleFunc("DELETE /v1/partner-targets", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		noContent(w, h.svc.Incentives.DeleteTarget(r.Context(), tenantOf(r), q.Get("partner_id"), q.Get("period")))
	})
	mux.HandleFunc("GET /v1/incentives/report", func(w http.ResponseWriter, r *http.Request) {
		out, err := h.svc.Incentives.Report(r.Context(), tenantOf(r), r.URL.Query().Get("period"))
		reply(w, out, err)
	})
	mux.HandleFunc("GET /v1/incentives/awards", func(w http.ResponseWriter, r *http.Request) {
		out, err := h.svc.Incentives.Awards(r.Context(), tenantOf(r), r.URL.Query().Get("period"))
		reply(w, out, err)
	})
	mux.HandleFunc("POST /v1/incentives/awards", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			PartnerID string `json:"partner_id"`
			Period    string `json:"period"`
			Currency  string `json:"currency"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			httpx.WriteError(w, err)
			return
		}
		out, err := h.svc.Incentives.Award(r.Context(), tenantOf(r), in.PartnerID, in.Period, in.Currency)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, out)
	})
	mux.HandleFunc("POST /v1/incentives/awards/{id}/apply", func(w http.ResponseWriter, r *http.Request) {
		out, err := h.svc.Incentives.ApplyAward(r.Context(), tenantOf(r), r.PathValue("id"))
		reply(w, out, err)
	})
}

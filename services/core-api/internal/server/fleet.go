package server

// DDPortugal fleet release (2026-12-22).
//
//	GET|PUT /v1/fleet-settings                       record kinds, problem kinds, limits, warn/block, grace, waiting charge
//	GET|POST /v1/fleet/records  DELETE …/{id}         insurance, inspections, licences, services, time off the road
//	GET /v1/fleet/alerts                             expired, due soon, never recorded
//	GET|POST /v1/fleet/shifts   DELETE …/{id}         chauffeur shifts, time off, leave (repeat weekly)
//	GET /v1/fleet/{utilisation|hours|punctuality|calendar}?from=&to=
//	GET /v1/dispatch/assignments/{id}/actuals        what really happened on a trip
//	POST /v1/dispatch/assignments/{id}/report        staff: a problem or the distance
//	GET /v1/trips/{token}/report-kinds, POST /v1/trips/{token}/report   the chauffeur's link

import (
	"net/http"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/tenantctx"
)

func (h *handlers) registerFleet(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/fleet-settings", h.fleetSettingsGet)
	mux.HandleFunc("PUT /v1/fleet-settings", h.fleetSettingsPut)
	mux.HandleFunc("GET /v1/fleet/records", h.fleetRecords)
	mux.HandleFunc("POST /v1/fleet/records", h.fleetRecordAdd)
	mux.HandleFunc("DELETE /v1/fleet/records/{id}", h.fleetRecordDelete)
	mux.HandleFunc("GET /v1/fleet/alerts", h.fleetAlerts)
	mux.HandleFunc("GET /v1/fleet/shifts", h.fleetShifts)
	mux.HandleFunc("POST /v1/fleet/shifts", h.fleetShiftAdd)
	mux.HandleFunc("DELETE /v1/fleet/shifts/{id}", h.fleetShiftDelete)
	mux.HandleFunc("GET /v1/fleet/utilisation", h.fleetReport("utilisation"))
	mux.HandleFunc("GET /v1/fleet/hours", h.fleetReport("hours"))
	mux.HandleFunc("GET /v1/fleet/punctuality", h.fleetReport("punctuality"))
	mux.HandleFunc("GET /v1/fleet/calendar", h.fleetReport("calendar"))
	mux.HandleFunc("GET /v1/dispatch/assignments/{id}/actuals", h.tripActuals)
	mux.HandleFunc("POST /v1/dispatch/assignments/{id}/report", h.staffTripReport)
	mux.HandleFunc("GET /v1/trips/{token}/report-kinds", h.chauffeurReportKinds)
	mux.HandleFunc("POST /v1/trips/{token}/report", h.chauffeurTripReport)
}

func (h *handlers) fleetSettingsGet(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Fleet.Settings(r.Context(), tenantOf(r))
	reply(w, out, err)
}

func (h *handlers) fleetSettingsPut(w http.ResponseWriter, r *http.Request) {
	var in model.FleetSettings
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	in.TenantID = tenantOf(r)
	out, err := h.svc.Fleet.PutSettings(r.Context(), &in)
	reply(w, out, err)
}

func (h *handlers) fleetRecords(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := h.svc.Fleet.Records(r.Context(), tenantOf(r), q.Get("subject_kind"), q.Get("subject_id"))
	reply(w, out, err)
}

func (h *handlers) fleetRecordAdd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SubjectKind string    `json:"subject_kind"`
		SubjectID   string    `json:"subject_id"`
		Kind        string    `json:"kind"`
		Title       string    `json:"title"`
		Reference   string    `json:"reference"`
		ExpiresAt   time.Time `json:"expires_at"`
		StartAt     time.Time `json:"start_at"`
		EndAt       time.Time `json:"end_at"`
		Downtime    bool      `json:"downtime"`
		CostMinor   int64     `json:"cost_minor"`
		Currency    string    `json:"currency"`
		Note        string    `json:"note"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.Fleet.AddRecord(r.Context(), model.FleetRecord{TenantID: tenantOf(r), SubjectKind: in.SubjectKind,
		SubjectID: in.SubjectID, Kind: in.Kind, Title: in.Title, Reference: in.Reference, ExpiresAt: in.ExpiresAt,
		StartAt: in.StartAt, EndAt: in.EndAt, Downtime: in.Downtime, CostMinor: in.CostMinor, Currency: strings.ToUpper(in.Currency),
		Note: in.Note, CreatedBy: tenantctx.Actor(r.Context())})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func noContent(w http.ResponseWriter, err error) {
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) fleetRecordDelete(w http.ResponseWriter, r *http.Request) {
	noContent(w, h.svc.Fleet.DeleteRecord(r.Context(), tenantOf(r), r.PathValue("id")))
}

func (h *handlers) fleetAlerts(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Fleet.Alerts(r.Context(), tenantOf(r))
	reply(w, out, err)
}

func (h *handlers) fleetShifts(w http.ResponseWriter, r *http.Request) {
	from, to, err := period(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.Fleet.Shifts(r.Context(), tenantOf(r), r.URL.Query().Get("crew_id"), from, to)
	reply(w, out, err)
}

func (h *handlers) fleetShiftAdd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CrewID      string    `json:"crew_id"`
		Kind        string    `json:"kind"`
		StartAt     time.Time `json:"start_at"`
		EndAt       time.Time `json:"end_at"`
		Note        string    `json:"note"`
		RepeatWeeks int       `json:"repeat_weeks"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.Fleet.AddShifts(r.Context(), model.Shift{TenantID: tenantOf(r), CrewID: in.CrewID, Kind: in.Kind,
		StartAt: in.StartAt, EndAt: in.EndAt, Note: strings.TrimSpace(in.Note), CreatedBy: tenantctx.Actor(r.Context())}, in.RepeatWeeks)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *handlers) fleetShiftDelete(w http.ResponseWriter, r *http.Request) {
	noContent(w, h.svc.Fleet.DeleteShift(r.Context(), tenantOf(r), r.PathValue("id")))
}

func (h *handlers) fleetReport(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		from, to, err := period(r)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		ctx, tid := r.Context(), tenantOf(r)
		var out any
		switch kind {
		case "utilisation":
			out, err = h.svc.Fleet.Utilisation(ctx, tid, from, to)
		case "hours":
			out, err = h.svc.Fleet.Hours(ctx, tid, from, to)
		case "punctuality":
			out, err = h.svc.Fleet.Punctuality(ctx, tid, from, to)
		default:
			out, err = h.svc.Fleet.Calendar(ctx, tid, from, to)
		}
		reply(w, out, err)
	}
}

func (h *handlers) tripActuals(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Fleet.Actuals(r.Context(), tenantOf(r), r.PathValue("id"))
	reply(w, out, err)
}

type tripReportIn struct {
	Kind  string `json:"kind"` // exception | distance
	Value string `json:"value"`
	Note  string `json:"note"`
}

func (h *handlers) staffTripReport(w http.ResponseWriter, r *http.Request) {
	var in tripReportIn
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.Fleet.Report(r.Context(), tenantOf(r), r.PathValue("id"), in.Kind, in.Value, in.Note, tenantctx.Actor(r.Context()))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *handlers) chauffeurReportKinds(w http.ResponseWriter, r *http.Request) {
	tid, _, err := h.svc.Trips.ParseToken(r.PathValue("token"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	st, err := h.svc.Fleet.Settings(r.Context(), tid)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st.ExceptionKinds)
}

func (h *handlers) chauffeurTripReport(w http.ResponseWriter, r *http.Request) {
	tid, aid, err := h.svc.Trips.ParseToken(r.PathValue("token"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var in tripReportIn
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.Fleet.Report(r.Context(), tid, aid, in.Kind, in.Value, in.Note, "chauffeur")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

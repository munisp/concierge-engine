package server

// DDPortugal guest e-mails (2026-12-21).
//
//	GET  /v1/notice-settings                         the business's e-mail settings
//	PUT  /v1/notice-settings                         save them
//	GET  /v1/bookings/{id}/notices                   e-mails sent for a booking
//	GET  /v1/bookings/{id}/notices/{kind}/preview    the e-mail as it would go out (?lang=en|pt), HTML
//	POST /v1/bookings/{id}/notices/{kind}            send it again now
//	PUT  /v1/dispatch/fleet/{id}/plate               {"plate": "..."}
//	PUT  /v1/dispatch/crew/{id}/phone                {"phone": "+351..."}

import (
	"net/http"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (h *handlers) registerNotices(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/notice-settings", h.noticeSettingsGet)
	mux.HandleFunc("PUT /v1/notice-settings", h.noticeSettingsPut)
	mux.HandleFunc("GET /v1/bookings/{id}/notices", h.bookingNotices)
	mux.HandleFunc("GET /v1/bookings/{id}/notices/{kind}/preview", h.bookingNoticePreview)
	mux.HandleFunc("POST /v1/bookings/{id}/notices/{kind}", h.bookingNoticeSend)
	mux.HandleFunc("PUT /v1/dispatch/fleet/{id}/plate", h.fleetPlate)
	mux.HandleFunc("PUT /v1/dispatch/crew/{id}/phone", h.crewPhone)
	mux.HandleFunc("PUT /v1/dispatch/fleet/{id}/details", h.fleetDetails)
	mux.HandleFunc("PUT /v1/dispatch/crew/{id}/details", h.crewDetails)
	mux.HandleFunc("PUT /v1/dispatch/crew/{id}/photo", h.crewPhoto)
	mux.HandleFunc("GET /v1/bookings/{id}/notices/{kind}/files/{name}", h.bookingNoticeFile)
}

func (h *handlers) noticeSettingsGet(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, h.svc.Notices.Settings(r.Context(), tenantOf(r)))
}

func (h *handlers) noticeSettingsPut(w http.ResponseWriter, r *http.Request) {
	var in model.NoticeSettings
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	in.TenantID = tenantOf(r)
	out, err := h.svc.Notices.PutSettings(r.Context(), &in)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *handlers) bookingNotices(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Notices.ForBooking(r.Context(), tenantOf(r), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *handlers) bookingNoticePreview(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	if lang != "" && lang != "en" && lang != "pt" {
		httpx.WriteError(w, httpx.ErrValidation)
		return
	}
	subject, _, htm, to, err := h.svc.Notices.Preview(r.Context(), tenantOf(r), r.PathValue("id"), r.PathValue("kind"), lang)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if r.URL.Query().Get("format") == "json" {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"subject": subject, "to": to, "html": htm})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src https:")
	_, _ = w.Write([]byte(htm))
}

func (h *handlers) bookingNoticeSend(w http.ResponseWriter, r *http.Request) {
	n, err := h.svc.Notices.Send(r.Context(), tenantOf(r), r.PathValue("id"), r.PathValue("kind"), "manual:"+domain.NewID(), true)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, n)
}

func (h *handlers) fleetPlate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Plate string `json:"plate"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.Dispatch.SetFleetPlate(r.Context(), tenantOf(r), r.PathValue("id"), in.Plate); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) crewPhone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Phone string `json:"phone"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.Dispatch.SetCrewPhone(r.Context(), tenantOf(r), r.PathValue("id"), in.Phone); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fleetDetails (DDPortugal FLT-01): PUT {"capacity": 3, "features": ["child seat", "wifi"]}.
func (h *handlers) fleetDetails(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Capacity int      `json:"capacity"`
		Features []string `json:"features"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.Dispatch.SetFleetDetails(r.Context(), tenantOf(r), r.PathValue("id"), in.Capacity, in.Features); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// crewPhoto: PUT {"photo_url": "https://..."}.
func (h *handlers) crewPhoto(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PhotoURL string `json:"photo_url"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.Dispatch.SetCrewPhoto(r.Context(), tenantOf(r), r.PathValue("id"), in.PhotoURL); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// bookingNoticeFile: the reservation PDF or calendar entry that goes with an e-mail, as it would go out.
func (h *handlers) bookingNoticeFile(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	if lang != "" && lang != "en" && lang != "pt" {
		httpx.WriteError(w, httpx.ErrValidation)
		return
	}
	files, err := h.svc.Notices.Files(r.Context(), tenantOf(r), r.PathValue("id"), r.PathValue("kind"), lang)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	for _, f := range files {
		if f.Name == r.PathValue("name") {
			w.Header().Set("Content-Type", f.ContentType)
			w.Header().Set("Content-Disposition", `attachment; filename="`+f.Name+`"`)
			_, _ = w.Write(f.Data)
			return
		}
	}
	httpx.WriteError(w, httpx.ErrNotFound)
}

// crewDetails (DDPortugal DSP-02 / FLT-02): PUT {"email": "...", "vehicle_ids": ["..."]}.
func (h *handlers) crewDetails(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email      string   `json:"email"`
		VehicleIDs []string `json:"vehicle_ids"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.Dispatch.SetCrewDetails(r.Context(), tenantOf(r), r.PathValue("id"), in.Email, in.VehicleIDs); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

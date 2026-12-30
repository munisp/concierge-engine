package server

// Register your business (public) and the platform admin's Businesses page (2026-12-30).
//
//	POST /v1/register                                   the form (public, rate-limited like other public routes)
//	POST /v1/register/confirm                           {token} from the e-mail link (public)
//	GET  /v1/platform/registrations?status=             requests, newest first (platform admin)
//	POST /v1/platform/registrations/{id}/approve        create the business + owner login
//	POST /v1/platform/registrations/{id}/reject         {reason}, e-mailed to the business
//	POST /v1/platform/registrations/{id}/resend-login   the owner's set-password e-mail again
//	POST /v1/platform/businesses                        New business: create it and the owner login now

import (
	"errors"
	"net/http"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (h *handlers) registerRegistrations(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/register", h.registerSubmit)
	mux.HandleFunc("POST /v1/register/confirm", h.registerConfirm)
	mux.HandleFunc("GET /v1/platform/registrations", h.registrationsList)
	mux.HandleFunc("POST /v1/platform/registrations/{id}/approve", h.registrationApprove)
	mux.HandleFunc("POST /v1/platform/registrations/{id}/reject", h.registrationReject)
	mux.HandleFunc("POST /v1/platform/registrations/{id}/resend-login", h.registrationResend)
	mux.HandleFunc("POST /v1/platform/businesses", h.businessCreate)
}

// writeRegErr: a form problem is a 422 that names the field; the rest as usual.
func writeRegErr(w http.ResponseWriter, err error) {
	var fe *domain.FieldError
	if errors.As(err, &fe) {
		httpx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": map[string]string{"code": "validation", "message": fe.Message, "field": fe.Field}})
		return
	}
	if errors.Is(err, domain.ErrLinkExpired) {
		httpx.WriteJSON(w, http.StatusGone, map[string]any{"error": map[string]string{"code": "expired", "message": err.Error()}})
		return
	}
	httpx.WriteError(w, err)
}

// publicView: what the business itself sees about its request.
func publicView(r *model.BusinessRegistration) map[string]any {
	return map[string]any{"status": r.Status, "business_name": r.BusinessName, "email": r.Email}
}

func (h *handlers) registerSubmit(w http.ResponseWriter, r *http.Request) {
	var in domain.RegistrationInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	reg, err := h.svc.Registrations.Submit(r.Context(), in)
	if err != nil {
		writeRegErr(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"status": reg.Status})
}

func (h *handlers) registerConfirm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	reg, err := h.svc.Registrations.Confirm(r.Context(), in.Token)
	if err != nil {
		writeRegErr(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, publicView(reg))
}

func (h *handlers) registrationsList(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.Registrations.List(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

func (h *handlers) registrationApprove(w http.ResponseWriter, r *http.Request) {
	reg, err := h.svc.Registrations.Approve(r.Context(), r.PathValue("id"))
	if err != nil {
		writeRegErr(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reg)
}

func (h *handlers) registrationReject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	reg, err := h.svc.Registrations.Reject(r.Context(), r.PathValue("id"), in.Reason)
	if err != nil {
		writeRegErr(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reg)
}

func (h *handlers) registrationResend(w http.ResponseWriter, r *http.Request) {
	reg, err := h.svc.Registrations.ResendLogin(r.Context(), r.PathValue("id"))
	if err != nil {
		writeRegErr(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reg)
}

func (h *handlers) businessCreate(w http.ResponseWriter, r *http.Request) {
	var in domain.RegistrationInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	reg, err := h.svc.Registrations.CreateDirect(r.Context(), in)
	if err != nil {
		writeRegErr(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, reg)
}

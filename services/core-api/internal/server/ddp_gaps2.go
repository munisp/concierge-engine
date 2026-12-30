package server

// DDPortugal gaps, wave 2 (2026-12-30).
//
//	POST /v1/pricing/try                      price tester (BKG-05)
//	GET  /v1/reports/channels?from=&to=       funnel by channel + handling times (KPI-02/05)
//	GET  /v1/notices/follow-up?days=          guest e-mails that bounced or were never delivered (TRK-06)
//	GET  /v1/dispatch/map?date=YYYY-MM-DD     dispatcher map + travel conflicts (DSP-04)
//	GET  /v1/hooks/meta/{tenant}              Meta webhook handshake (CHN-02)
//	POST /v1/hooks/meta/{tenant}              Meta lead-ad leads, signed with the app secret

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/httpx"
)

func (h *handlers) registerDDPGaps2(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/pricing/try", h.pricingTry)
	mux.HandleFunc("GET /v1/reports/channels", h.channelReport)
	mux.HandleFunc("GET /v1/notices/follow-up", h.noticeFollowUps)
	mux.HandleFunc("GET /v1/dispatch/map", h.dispatchMap)
	mux.HandleFunc("GET /v1/hooks/meta/{tenant}", h.metaVerify)
	mux.HandleFunc("POST /v1/hooks/meta/{tenant}", h.metaLeads)
}

func (h *handlers) pricingTry(w http.ResponseWriter, r *http.Request) {
	var in domain.PriceTryInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.Booking.TryPrice(r.Context(), tenantOf(r), in)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) channelReport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	to := time.Now()
	from := to.AddDate(0, 0, -30)
	if t, err := time.Parse("2006-01-02", q.Get("from")); err == nil {
		from = t
	}
	if t, err := time.Parse("2006-01-02", q.Get("to")); err == nil {
		to = t.Add(24*time.Hour - time.Second)
	}
	res, err := h.svc.ChannelReport(r.Context(), tenantOf(r), from, to)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) noticeFollowUps(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 90 {
		days = 7
	}
	list, err := h.svc.Notices.FollowUps(r.Context(), tenantOf(r), days)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"notices": list})
}

func (h *handlers) dispatchMap(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.Dispatch.Map(r.Context(), tenantOf(r), r.URL.Query().Get("date"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

// metaVerify answers Meta's subscription handshake.
func (h *handlers) metaVerify(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	want := os.Getenv("META_VERIFY_TOKEN")
	if want == "" || q.Get("hub.mode") != "subscribe" || !hmac.Equal([]byte(q.Get("hub.verify_token")), []byte(want)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	_, _ = io.WriteString(w, q.Get("hub.challenge"))
}

func (h *handlers) metaLeads(w http.ResponseWriter, r *http.Request) {
	secret := os.Getenv("META_APP_SECRET")
	if secret == "" {
		http.Error(w, "Meta is not connected", http.StatusServiceUnavailable)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := strings.TrimPrefix(r.Header.Get("X-Hub-Signature-256"), "sha256=")
	if got, err := hex.DecodeString(sig); err != nil || !hmac.Equal(got, mac.Sum(nil)) {
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}
	tenant := r.PathValue("tenant")
	if _, err := h.svc.Store.Tenants().Get(r.Context(), tenant); err != nil {
		http.Error(w, "unknown business", http.StatusNotFound)
		return
	}
	var hook domain.MetaWebhook
	if err := json.Unmarshal(body, &hook); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	res, err := h.svc.Leads.FromMeta(r.Context(), tenant, hook)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

package server

import (
	"net/http"
	"strconv"

	"concierge-engine/services/core-api/internal/httpx"
)

func (h *handlers) registerSearch(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/search", h.search)
	mux.HandleFunc("POST /api/search/reindex", h.searchReindex)
}

func (h *handlers) search(w http.ResponseWriter, r *http.Request) {
	if h.svc.Search == nil {
		w.Header().Set("Retry-After", "300")
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "search_not_configured",
		})
		return
	}
	q := r.URL.Query().Get("q")
	typ := r.URL.Query().Get("type")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 20
	}
	res, err := h.svc.Search.Search(r.Context(), tenantOf(r), q, typ, limit)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"results": res})
}

func (h *handlers) searchReindex(w http.ResponseWriter, r *http.Request) {
	if h.svc.Search == nil {
		w.Header().Set("Retry-After", "300")
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "search_not_configured",
		})
		return
	}
	n, err := h.svc.Search.BulkReindex(r.Context(), tenantOf(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"indexed": n})
}

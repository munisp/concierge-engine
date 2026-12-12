package server

// Phase 78: GA migration endpoint. Dry-run is the default posture — the
// caller must pass dry_run=false explicitly to commit anything.

import (
	"net/http"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/httpx"
)

type migrateGARequest struct {
	DryRun *bool           `json:"dry_run"` // nil = true (safe default)
	Bundle domain.GABundle `json:"bundle"`
}

func (h *handlers) migrateGA(w http.ResponseWriter, r *http.Request) {
	var req migrateGARequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	dry := true
	if req.DryRun != nil {
		dry = *req.DryRun
	}
	rep, err := h.svc.Tenants.ImportGA(r.Context(), &req.Bundle, dry)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	status := http.StatusOK
	if !dry && rep.Created > 0 && rep.Rejected == 0 {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, rep)
}

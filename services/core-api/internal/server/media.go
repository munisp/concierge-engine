package server

// Phase 31: media pipeline. Tenants upload site imagery (hero, service
// cards) as JSON base64; the platform stores it tenant-scoped and serves
// it publicly under /site/{slug}/media/{id} with long cache headers. The
// public URL never carries the tenant id — the slug resolves the tenant
// and the media row must belong to it (cross-tenant ids 404).
//
// SVG is refused (scriptable markup on the platform origin = XSS); the
// decoded payload is sniffed and must match the declared raster type.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (h *handlers) registerMedia(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/media", h.uploadMedia)
	mux.HandleFunc("GET /v1/media", h.listMedia)
	// GET /v1/media/{id}/raw: tenant-scoped binary read for console
	// thumbnails (Catalog page, Studio media library). The public,
	// slug-scoped /site/{slug}/media/{id} path stays the site-facing one.
	mux.HandleFunc("GET /v1/media/{id}/raw", h.rawMedia)
	mux.HandleFunc("DELETE /v1/media/{id}", h.deleteMedia)
	// PUT /v1/catalog/{id}: mutable catalog fields — currently the card
	// image (Phase 31). i18n maps continue to be written by the studio.
	mux.HandleFunc("PUT /v1/catalog/{id}", h.updateCatalogService)
}

// uploadMaxBody caps the JSON envelope: 8 MB decoded ≈ 10.7 MB base64
// plus field overhead; 12 MB gives headroom without opening the door.
const uploadMaxBody = 12 << 20

func (h *handlers) uploadMedia(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind        string `json:"kind"`
		ContentType string `json:"content_type"`
		DataB64     string `json:"data_base64"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, uploadMaxBody)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.WriteError(w, httpx.ErrValidation)
		return
	}
	body.ContentType = strings.ToLower(strings.TrimSpace(body.ContentType))
	if !model.MediaContentTypes[body.ContentType] {
		httpx.WriteError(w, httpx.ErrValidation)
		return
	}
	switch body.Kind {
	case "", model.MediaKindMisc:
		body.Kind = model.MediaKindMisc
	case model.MediaKindHero, model.MediaKindService:
	default:
		httpx.WriteError(w, httpx.ErrValidation)
		return
	}
	data, err := base64.StdEncoding.DecodeString(body.DataB64)
	if err != nil || len(data) == 0 || len(data) > model.MaxMediaBytes {
		httpx.WriteError(w, httpx.ErrValidation)
		return
	}
	// Sniff: the declared type must match the payload (webp reports as
	// image/webp on Go 1.21+; accept the declared type when the sniffer
	// only recognizes the container family).
	sniffed := http.DetectContentType(data)
	if sniffed != body.ContentType &&
		!(body.ContentType == "image/webp" && sniffed == "image/webp") &&
		!(strings.HasPrefix(body.ContentType, "image/") && strings.HasPrefix(sniffed, "image/")) {
		httpx.WriteError(w, httpx.ErrValidation)
		return
	}
	tenantID := tenantOf(r)
	md := &model.Media{
		ID:          domain.NewID(),
		TenantID:    tenantID,
		Kind:        body.Kind,
		ContentType: body.ContentType,
		Data:        data,
		SizeBytes:   len(data),
		CreatedAt:   h.svc.Now().UTC(),
	}
	if err := h.svc.Store.Media().Put(r.Context(), md); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.Store.Tenants().Get(r.Context(), tenantID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	md.Data = nil // never serialize bytes
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"media": md,
		"url":   h.svc.PublicBase() + "/site/" + t.Slug + "/media/" + md.ID,
	})
}

func (h *handlers) listMedia(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.Store.Media().List(r.Context(), tenantOf(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

func (h *handlers) deleteMedia(w http.ResponseWriter, r *http.Request) {
	tenantID := tenantOf(r)
	id := r.PathValue("id")
	// Scrub every reference BEFORE the delete (Phase 33): a catalog
	// image_id, hero_image_id or gallery_ids entry pointing at a deleted
	// asset is a broken img on the public site. Scrub first so a scrub
	// failure leaves media+refs consistent (media still exists); the
	// reverse order would leave dangling refs on a half-failure.
	if err := h.scrubMediaRefs(r.Context(), tenantID, id); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.Store.Media().Delete(r.Context(), tenantID, id); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// scrubMediaRefs clears all tenant references to a media id: catalog card
// images (including INACTIVE services — ListAll), the landing hero, and
// the gallery strip.
func (h *handlers) scrubMediaRefs(ctx context.Context, tenantID, id string) error {
	services, err := h.svc.Store.Catalog().ListAll(ctx, tenantID)
	if err != nil {
		return err
	}
	for i := range services {
		if services[i].ImageID == id {
			services[i].ImageID = ""
			if err := h.svc.Store.Catalog().Update(ctx, &services[i]); err != nil {
				return err
			}
		}
	}
	// Guest e-mails (DDPortugal, 2026-12-30): the business logo and chauffeur photos uploaded here.
	suffix := "/media/" + id
	if st, err := h.svc.Store.Notices().GetSettings(ctx, tenantID); err == nil && strings.HasSuffix(st.LogoURL, suffix) {
		st.LogoURL = ""
		if err := h.svc.Store.Notices().PutSettings(ctx, st); err != nil {
			return err
		}
	}
	if crew, err := h.svc.Store.Dispatch().ListCrew(ctx, tenantID); err == nil {
		for _, c := range crew {
			if strings.HasSuffix(c.PhotoURL, suffix) {
				if err := h.svc.Store.Dispatch().SetCrewPhoto(ctx, tenantID, c.ID, ""); err != nil {
					return err
				}
			}
		}
	}
	t, err := h.svc.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return err
	}
	changed := false
	if t.SiteConfig.HeroImageID == id {
		t.SiteConfig.HeroImageID = ""
		changed = true
	}
	if len(t.SiteConfig.GalleryIDs) > 0 {
		keep := t.SiteConfig.GalleryIDs[:0]
		for _, g := range t.SiteConfig.GalleryIDs {
			if g != id {
				keep = append(keep, g)
			}
		}
		if len(keep) != len(t.SiteConfig.GalleryIDs) {
			t.SiteConfig.GalleryIDs = keep
			changed = true
		}
	}
	if changed {
		return h.svc.Store.Tenants().UpdateConfig(ctx, t)
	}
	return nil
}

// rawMedia streams one tenant-owned asset back with its stored content
// type. Console-only (X-Tenant-ID scoped); ids are uuids and content is
// immutable per id, so a long cache header is safe here too.
func (h *handlers) rawMedia(w http.ResponseWriter, r *http.Request) {
	md, err := h.svc.Store.Media().Get(r.Context(), tenantOf(r), r.PathValue("id"))
	if err == nil && model.MediaPrivate(md.Kind) {
		err = httpx.ErrNotFound // a rider's song and photo: only their track link serves them
	}
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.Header().Set("Content-Type", md.ContentType)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(md.Data)
}

// updateCatalogService applies mutable catalog fields to an existing
// service (Phase 32: price, rates, vertical, active flag — the console
// Catalog page edits these; image_id from Phase 31). The record is loaded
// first so untouched fields survive — this is a PATCH-shaped PUT, not a
// wholesale replace. The i18n maps continue to be written by the studio.
func (h *handlers) updateCatalogService(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name         *string `json:"name"`
		Vertical     *string `json:"vertical"`
		Currency     *string `json:"currency"`
		BaseMinor    *int64  `json:"base_minor"`
		PerKMMinor   *int64  `json:"per_km_minor"`
		PerHourMinor *int64  `json:"per_hour_minor"`
		AutoQuotable *bool   `json:"auto_quotable"`
		Active       *bool   `json:"active"`
		ImageID      *string `json:"image_id"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.WriteError(w, err)
		return
	}
	tenantID := tenantOf(r)
	// Get (not List): List filters on Active — a deactivated service must
	// still be findable here so it can be edited and reactivated.
	svc, err := h.svc.Store.Catalog().Get(r.Context(), tenantID, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	before := struct {
		Currency                            string
		BaseMinor, PerKMMinor, PerHourMinor int64
	}{svc.Currency, svc.BaseMinor, svc.PerKMMinor, svc.PerHourMinor}
	// Scalar fields: reject explicit empties/negatives on the keys the
	// create path requires, so an update cannot push the record into a
	// state Add would refuse.
	if body.Name != nil {
		v, err := domain.CleanCatalogName(*body.Name)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		svc.Name = v
	}
	if body.Vertical != nil {
		v, err := domain.CleanCatalogVertical(*body.Vertical)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		svc.Vertical = v
	}
	if body.Currency != nil {
		v, err := domain.CleanCatalogCurrency(*body.Currency)
		if err == nil {
			v, err = h.svc.MatchBusinessCurrency(r.Context(), svc.TenantID, v)
		}
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		svc.Currency = v
	}
	if body.BaseMinor != nil {
		if *body.BaseMinor < 0 {
			httpx.WriteError(w, httpx.ErrValidation)
			return
		}
		svc.BaseMinor = *body.BaseMinor
	}
	if body.PerKMMinor != nil {
		if *body.PerKMMinor < 0 {
			httpx.WriteError(w, httpx.ErrValidation)
			return
		}
		svc.PerKMMinor = *body.PerKMMinor
	}
	if body.PerHourMinor != nil {
		if *body.PerHourMinor < 0 {
			httpx.WriteError(w, httpx.ErrValidation)
			return
		}
		svc.PerHourMinor = *body.PerHourMinor
	}
	if body.AutoQuotable != nil {
		svc.AutoQuotable = *body.AutoQuotable
	}
	if body.Active != nil {
		svc.Active = *body.Active
	}
	if body.ImageID != nil {
		if *body.ImageID != "" {
			// The image must exist and belong to this tenant — a dangling or
			// cross-tenant id is rejected, not silently stored.
			if md, err := h.svc.Store.Media().Get(r.Context(), tenantID, *body.ImageID); err != nil || model.MediaPrivate(md.Kind) {
				httpx.WriteError(w, httpx.ErrValidation)
				return
			}
		}
		svc.ImageID = *body.ImageID
	}
	// DDPortugal FIN-09: a price change needs a reason when the business requires one.
	type prices struct {
		Currency                            string
		BaseMinor, PerKMMinor, PerHourMinor int64
	}
	after := prices{svc.Currency, svc.BaseMinor, svc.PerKMMinor, svc.PerHourMinor}
	reason, priceChanged := "", after != before
	if priceChanged {
		var ok bool
		if reason, ok = h.checkReason(w, r); !ok {
			return
		}
	}
	if err := h.svc.Store.Catalog().Update(r.Context(), svc); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if priceChanged {
		h.logPrice(r, "catalog_price", "catalog_service", svc.ID, reason, before, after)
	}
	httpx.WriteJSON(w, http.StatusOK, svc)
}

// siteMedia serves a media asset publicly. The tenant comes from the URL
// slug and the row must belong to it; content is immutable per id, so the
// response is cacheable for a day (re-uploads get a new id).
func (h *handlers) siteMedia(w http.ResponseWriter, r *http.Request) {
	t, err := h.svc.Store.Tenants().GetBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	md, err := h.svc.Store.Media().Get(r.Context(), t.ID, r.PathValue("mediaID"))
	if err == nil && model.MediaPrivate(md.Kind) {
		err = httpx.ErrNotFound // a rider's song and photo are theirs: only their track link serves them
	}
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.Header().Set("Content-Type", md.ContentType)
	w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(md.Data)
}

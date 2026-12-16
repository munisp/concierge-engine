package server

// Farm-in routes (Phase AG): farm a transport item into LiveryOS and
// read back live supply-side status. The routes exist always; when the
// seam is not configured (svc.FarmIn == nil) they answer 503 with an
// honest code — a farmed-looking response without a farm is the worst
// possible lie.

import (
	"net/http"

	"concierge-engine/services/core-api/internal/httpx"
)

func (h *handlers) registerFarmIn(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/requests/{id}/farm-in", h.farmInItem)
	mux.HandleFunc("GET /v1/requests/{id}/farm-ins", h.listFarmIns)
}

type farmInBody struct {
	ItemID string `json:"item_id"`
}

func (h *handlers) farmInItem(w http.ResponseWriter, r *http.Request) {
	if h.svc.FarmIn == nil {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "farm_in_not_configured",
		})
		return
	}
	var body farmInBody
	if err := httpx.Decode(r, &body); err != nil || body.ItemID == "" {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]string{
			"error": "item_id required",
		})
		return
	}
	tenant := tenantOf(r)
	sr, err := h.svc.Booking.GetRequest(r.Context(), tenant, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	// Give LiveryOS the trip's end points when the booking has none, so it can price by distance.
	if h.svc.Geo != nil {
		for i := range sr.Items {
			it := &sr.Items[i]
			if it.ID != body.ItemID {
				continue
			}
			if it.PickupLat == 0 && it.PickupLng == 0 && it.PickupAddress != "" {
				if g, gerr := h.svc.Geo.Geocode(r.Context(), it.PickupAddress); gerr == nil {
					it.PickupLat, it.PickupLng = g.Lat, g.Lng
				}
			}
			if it.DropoffLat == 0 && it.DropoffLng == 0 && it.DropoffAddress != "" {
				if g, gerr := h.svc.Geo.Geocode(r.Context(), it.DropoffAddress); gerr == nil {
					it.DropoffLat, it.DropoffLng = g.Lat, g.Lng
				}
			}
		}
	}
	rec, err := h.svc.FarmIn.FarmItem(r.Context(), tenant, sr, body.ItemID)
	if err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]string{
			"error": err.Error(),
		})
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, rec)
}

func (h *handlers) listFarmIns(w http.ResponseWriter, r *http.Request) {
	if h.svc.FarmIn == nil {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "farm_in_not_configured",
		})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h.svc.FarmIn.ListForRequest(
		tenantOf(r), r.PathValue("id")))
}

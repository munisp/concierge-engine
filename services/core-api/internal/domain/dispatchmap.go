package domain

// DDPortugal DSP-04 (2026-12-30): the dispatcher's map of one day — every job's pick-up and drop-off, where the
// cars on a live trip are now, and chauffeurs whose next pick-up looks too far to reach in time.

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

type MapJob struct {
	BookingID    string  `json:"booking_id"`
	ClientName   string  `json:"client_name,omitempty"`
	PickupAt     int64   `json:"pickup_at"`
	Pickup       string  `json:"pickup"`
	Dropoff      string  `json:"dropoff,omitempty"`
	PickupLat    float64 `json:"pickup_lat,omitempty"`
	PickupLng    float64 `json:"pickup_lng,omitempty"`
	DropoffLat   float64 `json:"dropoff_lat,omitempty"`
	DropoffLng   float64 `json:"dropoff_lng,omitempty"`
	Status       string  `json:"status"` // the trip status, or UNASSIGNED
	Chauffeur    string  `json:"chauffeur,omitempty"`
	CrewID       string  `json:"crew_id,omitempty"`
	Vehicle      string  `json:"vehicle,omitempty"`
	CarLat       float64 `json:"car_lat,omitempty"` // latest position while the trip is live
	CarLng       float64 `json:"car_lng,omitempty"`
	CarAt        string  `json:"car_at,omitempty"`
	NoLocation   bool    `json:"no_location,omitempty"` // the address could not be placed on the map
}

type MapConflict struct {
	Chauffeur string `json:"chauffeur"`
	First     string `json:"first_booking_id"`
	Second    string `json:"second_booking_id"`
	Message   string `json:"message"`
}

type DispatchMap struct {
	Day       string        `json:"day"`
	Jobs      []MapJob      `json:"jobs"`
	Conflicts []MapConflict `json:"conflicts"`
}

const mapSpeedKMH = 40.0 // city driving estimate for the travel check

var liveTrip = map[string]bool{"EN_ROUTE_TO_PICKUP": true, "ARRIVED": true, "PASSENGER_ON_BOARD": true, "IN_TRIP": true}

func (svc *DispatchService) Map(ctx context.Context, tenantID, day string) (*DispatchMap, error) {
	t, err := svc.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	zone := TenantZone(t, "")
	start, err := time.ParseInLocation("2006-01-02", day, zone)
	if err != nil {
		start = svc.s.Now().In(zone)
		start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, zone)
	}
	end := start.Add(24 * time.Hour)
	// Only the day's jobs are looked at closely: bookings and their requests are read in bulk, then filtered by
	// pick-up time, so a busy business is not read one booking at a time.
	st := svc.s.Store
	bookings, err := st.Bookings().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	reqIDs := make([]string, 0, len(bookings))
	for _, b := range bookings {
		if b.RequestID != "" && b.State != "CANCELLED" {
			reqIDs = append(reqIDs, b.RequestID)
		}
	}
	reqs := map[string]model.ServiceRequest{}
	for i := 0; i < len(reqIDs); i += 1000 {
		got, err := st.Requests().ByIDs(ctx, tenantID, reqIDs[i:min(i+1000, len(reqIDs))])
		if err != nil {
			return nil, err
		}
		for _, r := range got {
			if len(r.Items) > 0 && r.State != model.StateCancelled && r.Items[0].PickupAt >= start.Unix() && r.Items[0].PickupAt < end.Unix() {
				reqs[r.ID] = r
			}
		}
	}
	out := &DispatchMap{Day: start.Format("2006-01-02"), Jobs: []MapJob{}, Conflicts: []MapConflict{}}
	if len(reqs) == 0 {
		return out, nil
	}
	crewName, fleetName := map[string]string{}, map[string]string{}
	if crew, err := st.Dispatch().ListCrew(ctx, tenantID); err == nil {
		for _, c := range crew {
			crewName[c.ID] = c.FullName
		}
	}
	if fleet, err := st.Dispatch().ListFleet(ctx, tenantID); err == nil {
		for _, f := range fleet {
			fleetName[f.ID] = f.Label
		}
	}
	asg := map[string]model.Assignment{} // latest assignment per booking
	if list, err := st.Dispatch().ListAssignments(ctx, tenantID); err == nil {
		for _, a := range list {
			if prev, ok := asg[a.BookingID]; !ok || a.SLADeadline.After(prev.SLADeadline) {
				asg[a.BookingID] = a
			}
		}
	}
	for _, bk := range bookings {
		req, ok := reqs[bk.RequestID]
		if !ok || bk.State == "CANCELLED" {
			continue
		}
		it := req.Items[0]
		j := MapJob{BookingID: bk.ID, PickupAt: it.PickupAt, Pickup: it.PickupAddress, Dropoff: it.DropoffAddress,
			PickupLat: it.PickupLat, PickupLng: it.PickupLng, DropoffLat: it.DropoffLat, DropoffLng: it.DropoffLng, Status: "UNASSIGNED"}
		if c, err := st.Clients().Get(ctx, tenantID, req.ClientID); err == nil {
			j.ClientName = c.FullName
		}
		if j.PickupLat == 0 && j.PickupLng == 0 && svc.s.Geo != nil && it.PickupAddress != "" {
			if g, err := svc.s.Geo.Geocode(ctx, it.PickupAddress); err == nil {
				j.PickupLat, j.PickupLng = g.Lat, g.Lng
			}
		}
		if j.DropoffLat == 0 && j.DropoffLng == 0 && svc.s.Geo != nil && it.DropoffAddress != "" {
			if g, err := svc.s.Geo.Geocode(ctx, it.DropoffAddress); err == nil {
				j.DropoffLat, j.DropoffLng = g.Lat, g.Lng
			}
		}
		j.NoLocation = j.PickupLat == 0 && j.PickupLng == 0
		if a, ok := asg[bk.ID]; ok && a.Status != "CANCELLED_TRIP" {
			j.Status, j.CrewID, j.Chauffeur, j.Vehicle = a.Status, a.CrewMemberID, crewName[a.CrewMemberID], fleetName[a.FleetResourceID]
			if liveTrip[a.Status] {
				if g, err := st.Dispatch().LatestGeoStamp(ctx, tenantID, a.ID); err == nil && g != nil {
					j.CarLat, j.CarLng, j.CarAt = g.Lat, g.Lng, g.At.Format(time.RFC3339)
				}
			}
		}
		out.Jobs = append(out.Jobs, j)
	}
	sort.Slice(out.Jobs, func(a, b int) bool { return out.Jobs[a].PickupAt < out.Jobs[b].PickupAt })
	// Travel check: can the chauffeur finish one job and reach the next pick-up in time?
	byCrew := map[string][]MapJob{}
	for _, j := range out.Jobs {
		if j.CrewID != "" {
			byCrew[j.CrewID] = append(byCrew[j.CrewID], j)
		}
	}
	for _, jobs := range byCrew {
		for i := 1; i < len(jobs); i++ {
			a, b := jobs[i-1], jobs[i]
			if a.NoLocation || b.NoLocation {
				continue
			}
			endLat, endLng := a.DropoffLat, a.DropoffLng
			tripMin := 0.0
			if endLat == 0 && endLng == 0 {
				endLat, endLng = a.PickupLat, a.PickupLng
			} else {
				tripMin = haversine(a.PickupLat, a.PickupLng, endLat, endLng) * 1.3 / mapSpeedKMH * 60
			}
			moveMin := haversine(endLat, endLng, b.PickupLat, b.PickupLng) * 1.3 / mapSpeedKMH * 60
			gapMin := float64(b.PickupAt-a.PickupAt) / 60
			if need := tripMin + moveMin; need > gapMin {
				out.Conflicts = append(out.Conflicts, MapConflict{Chauffeur: a.Chauffeur, First: a.BookingID, Second: b.BookingID,
					Message: fmt.Sprintf("%s: about %d min of driving between the %s and %s pick-ups, but only %d min apart.",
						a.Chauffeur, int(math.Ceil(need)), time.Unix(a.PickupAt, 0).In(zone).Format("15:04"),
						time.Unix(b.PickupAt, 0).In(zone).Format("15:04"), int(gapMin))})
			}
		}
	}
	return out, nil
}

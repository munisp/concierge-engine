package domain

// Dispatch desk: the bookings a dispatcher works from. A confirmed booking
// shows here with who, where and when, and its assignment once it has one,
// so the console can assign a car and chauffeur (or the best match) and
// hand the chauffeur their link. Before this the console had no booking
// list at all, so nothing booked on screen could ever be dispatched.

import (
	"context"
	"sort"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

// DispatchBooking is one row of the dispatch desk.
type DispatchBooking struct {
	ID               string    `json:"id"`
	State            string    `json:"state"`
	CreatedAt        time.Time `json:"created_at"`
	ClientName       string    `json:"client_name,omitempty"`
	ClientPhone      string    `json:"client_phone,omitempty"`
	PickupAddress    string    `json:"pickup_address,omitempty"`
	DropoffAddress   string    `json:"dropoff_address,omitempty"`
	PickupAt         int64     `json:"pickup_at,omitempty"`
	VehicleClass     string    `json:"vehicle_class,omitempty"`
	TotalMinor       int64     `json:"total_minor"`
	Currency         string    `json:"currency,omitempty"`
	AssignmentID     string    `json:"assignment_id,omitempty"`
	AssignmentStatus string    `json:"assignment_status,omitempty"`
	RequestID        string    `json:"request_id,omitempty"`
	ItemID           string    `json:"item_id,omitempty"`
	// LiveryOS is set once the trip was handed to LiveryOS (farm-in).
	LiveryOS *FarmInDetail `json:"liveryos,omitempty"`
}

// Bookings lists the tenant's bookings, newest first, each with its trip
// details and current assignment. Missing pieces (a deleted client, an old
// quote) leave fields empty rather than failing the list.
func (svc *DispatchService) Bookings(ctx context.Context, tenantID string) ([]DispatchBooking, error) {
	st := svc.s.Store
	bookings, err := st.Bookings().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	assignments, err := st.Dispatch().ListAssignments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	byBooking := map[string]model.Assignment{}
	for _, a := range assignments {
		if prev, ok := byBooking[a.BookingID]; !ok || a.SLADeadline.After(prev.SLADeadline) {
			byBooking[a.BookingID] = a
		}
	}
	out := make([]DispatchBooking, 0, len(bookings))
	for _, b := range bookings {
		row := DispatchBooking{ID: b.ID, State: b.State, CreatedAt: b.CreatedAt, RequestID: b.RequestID}
		if q, err := st.Quotes().Get(ctx, tenantID, b.QuoteID); err == nil {
			row.TotalMinor, row.Currency = q.TotalMinor, q.Currency
		}
		if r, err := st.Requests().Get(ctx, tenantID, b.RequestID); err == nil {
			if len(r.Items) > 0 {
				it := r.Items[0]
				row.PickupAddress, row.DropoffAddress = it.PickupAddress, it.DropoffAddress
				row.PickupAt, row.VehicleClass = it.PickupAt, it.VehicleClass
				row.ItemID = it.ID
				if svc.s.FarmIn != nil {
					if d, ok := svc.s.FarmIn.DetailForItem(tenantID, b.RequestID, it.ID); ok {
						row.LiveryOS = d
					}
				}
			}
			if c, err := st.Clients().Get(ctx, tenantID, r.ClientID); err == nil {
				row.ClientName, row.ClientPhone = c.FullName, c.Phone
			}
		}
		if a, ok := byBooking[b.ID]; ok {
			row.AssignmentID, row.AssignmentStatus = a.ID, a.Status
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

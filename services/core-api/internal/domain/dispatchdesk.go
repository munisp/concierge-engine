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

// BookingsDefaultLimit is the page size when the caller asks for none.
// The desk works from recent bookings; older ones page in with offset.
const BookingsDefaultLimit = 200

// Bookings lists the tenant's bookings, newest first, each with its trip
// details and current assignment. Missing pieces (a deleted client, an old
// quote) leave fields empty rather than failing the list.
//
// Only one page (limit rows from offset) is filled in: filling every
// booking took 3 lookups each, 10 s at ~4,700 bookings (test round 3, D8).
// total is the number of bookings before paging.
func (svc *DispatchService) Bookings(ctx context.Context, tenantID string, limit, offset int) (rows []DispatchBooking, total int, err error) {
	st := svc.s.Store
	bookings, err := st.Bookings().List(ctx, tenantID)
	if err != nil {
		return nil, 0, err
	}
	sort.SliceStable(bookings, func(i, j int) bool { return bookings[i].CreatedAt.After(bookings[j].CreatedAt) })
	total = len(bookings)
	if limit <= 0 {
		limit = BookingsDefaultLimit
	}
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	bookings = bookings[offset:end]
	assignments, err := st.Dispatch().ListAssignments(ctx, tenantID)
	if err != nil {
		return nil, 0, err
	}
	byBooking := map[string]model.Assignment{}
	for _, a := range assignments {
		if prev, ok := byBooking[a.BookingID]; !ok || a.SLADeadline.After(prev.SLADeadline) {
			byBooking[a.BookingID] = a
		}
	}
	clients := map[string]*model.Client{}
	// Requests in batches of 1,000 rather than one read per booking (the
	// full export lists every booking: ~8,000 took over a minute).
	reqs := map[string]*model.ServiceRequest{}
	ids := make([]string, 0, len(bookings))
	for _, b := range bookings {
		if b.RequestID != "" {
			ids = append(ids, b.RequestID)
		}
	}
	for start := 0; start < len(ids); start += 1000 {
		got, err := st.Requests().ByIDs(ctx, tenantID, ids[start:min(start+1000, len(ids))])
		if err != nil {
			break // fall back to one read per booking below
		}
		for i := range got {
			reqs[got[i].ID] = &got[i]
		}
	}
	out := make([]DispatchBooking, 0, len(bookings))
	for _, b := range bookings {
		row := DispatchBooking{ID: b.ID, State: b.State, CreatedAt: b.CreatedAt, RequestID: b.RequestID}
		if q, err := st.Quotes().Get(ctx, tenantID, b.QuoteID); err == nil {
			row.TotalMinor, row.Currency = q.TotalMinor, q.Currency
		}
		r, ok := reqs[b.RequestID]
		if !ok {
			if got, err := st.Requests().Get(ctx, tenantID, b.RequestID); err == nil {
				r = got
			}
		}
		if r != nil {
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
			c, seen := clients[r.ClientID]
			if !seen {
				if got, err := st.Clients().Get(ctx, tenantID, r.ClientID); err == nil {
					c = got
				}
				clients[r.ClientID] = c
			}
			if c != nil {
				row.ClientName, row.ClientPhone = c.FullName, c.Phone
			}
		}
		if a, ok := byBooking[b.ID]; ok {
			row.AssignmentID, row.AssignmentStatus = a.ID, a.Status
		}
		out = append(out, row)
	}
	return out, total, nil
}

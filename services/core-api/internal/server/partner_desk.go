package server

// Partner desk: the signed-in screen for a business's demand partners — a
// hotel's front desk booking cars for its guests, or a referral partner
// (travel agency, transport company, tour operator) sending passengers.
// The partner signs in through Keycloak with the "partner" role; the token
// carries org_id (the business) and partner_id, and tenantctx lets that
// token reach /v1/partner/* only. A partner API key reaches the same routes.
//
//	GET  /v1/partner/me         who the partner is, the business, its services
//	POST /v1/partner/bookings   a car for a guest: request → instant quote →
//	                            for desk-billed partners, confirmed on the
//	                            monthly account (no card); else the quote
//	                            waits and the concierge sends the guest a link
//	GET  /v1/partner/rides      the partner's guests' rides with live status
//	                            and a tracking link to send the guest
//	GET  /v1/partner/statements the partner's monthly statements (accruing,
//	                            due, paid) with a pay link for the due ones

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (h *handlers) registerPartnerDesk(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/partner/me", h.partnerDeskMe)
	mux.HandleFunc("POST /v1/partner/bookings", h.partnerDeskBook)
	mux.HandleFunc("GET /v1/partner/rides", h.partnerDeskRides)
	mux.HandleFunc("GET /v1/partner/statements", h.partnerDeskStatements)
}

type partnerDeskService struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	Price    int64  `json:"from_minor"` // catalog base price; the quote applies the partner's rate card
}

func (h *handlers) partnerDeskData(r *http.Request) (*model.Tenant, *model.Partner, []model.CatalogService, error) {
	tid, pid, err := partnerOf(r)
	if err != nil {
		return nil, nil, nil, err
	}
	p, err := h.svc.Store.Partners().Get(r.Context(), tid, pid)
	if err != nil {
		return nil, nil, nil, err
	}
	if p.Status == "SUSPENDED" {
		return nil, nil, nil, httpx.ErrForbidden
	}
	t, err := h.svc.Store.Tenants().Get(r.Context(), tid)
	if err != nil {
		return nil, nil, nil, err
	}
	all, err := h.svc.Store.Catalog().List(r.Context(), tid)
	if err != nil {
		return nil, nil, nil, err
	}
	var services []model.CatalogService
	for _, s := range all {
		if s.Active {
			services = append(services, s)
		}
	}
	return t, p, services, nil
}

func (h *handlers) partnerDeskMe(w http.ResponseWriter, r *http.Request) {
	t, p, services, err := h.partnerDeskData(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	kind := p.Kind
	if kind == "" {
		kind = model.PartnerKindTourOperator
	}
	notice, allowed := h.svc.Profit.DeskRules(r.Context(), t.ID, p.ID)
	out := make([]partnerDeskService, 0, len(services))
	for _, s := range services {
		if allowed != nil && !allowed[s.ID] {
			continue
		}
		out = append(out, partnerDeskService{ID: s.ID, Name: siteServiceName(s.Name), Currency: s.Currency, Price: s.BaseMinor})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"partner_id": p.ID, "partner_name": p.Name, "kind": kind,
		"monthly_account": p.BillToDesk, "has_location": p.Lat != 0 || p.Lng != 0,
		"business_name": t.Name, "time_zone": siteZone(t, services).String(),
		"services": out, "min_notice_hours": notice,
		// Bookings open once the business has vetted this partner (2026-12-15: everyone is vetted).
		"can_book": p.Status == "VETTED", "status": p.Status,
	})
}

type partnerDeskBooking struct {
	GuestName  string `json:"guest_name"`
	GuestPhone string `json:"guest_phone"`
	GuestEmail string `json:"guest_email"`
	Room       string `json:"room"` // room number or the partner's own reference
	FromHere   bool   `json:"from_here"`
	Pickup     string `json:"pickup"`
	Dropoff    string `json:"dropoff"`
	Date       string `json:"date"` // YYYY-MM-DD, in the business's zone
	Time       string `json:"time"` // HH:MM
	Passengers int    `json:"passengers"`
	ServiceID  string `json:"service_id"`
	Notes      string `json:"notes"`
	// DDPortugal booking details (2026-12-21), all optional.
	FlightNumber    string `json:"flight_number,omitempty"`
	ClientReference string `json:"client_reference,omitempty"`
	ChildSeat       string `json:"child_seat,omitempty"`
	// Key makes a retried submit (double click, flaky network) book once.
	Key string `json:"idempotency_key"`
}

func clip(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}

func (h *handlers) partnerDeskBook(w http.ResponseWriter, r *http.Request) {
	t, p, services, err := h.partnerDeskData(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if p.Status != "VETTED" {
		httpx.WriteJSON(w, http.StatusForbidden, map[string]any{"error": map[string]string{"code": "not_vetted",
			"message": t.Name + " has not approved this desk yet. Bookings open once it has."}})
		return
	}
	var in partnerDeskBooking
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	in.GuestName, in.GuestPhone, in.GuestEmail = clip(in.GuestName, 120), clip(in.GuestPhone, 24), clip(in.GuestEmail, 254)
	in.Room, in.Pickup, in.Dropoff, in.Notes = clip(in.Room, 40), clip(in.Pickup, 200), clip(in.Dropoff, 200), clip(in.Notes, 500)
	in.Key = clip(in.Key, 80)
	if in.FromHere && in.Pickup == "" {
		in.Pickup = p.Name
	}

	var problems []string
	if in.GuestName == "" {
		problems = append(problems, "guest_name: the guest's name is needed")
	}
	if in.GuestPhone == "" && in.GuestEmail == "" {
		problems = append(problems, "guest_phone: a phone or e-mail for the guest is needed")
	}
	if in.GuestPhone != "" && !sitePhoneRe.MatchString(in.GuestPhone) {
		problems = append(problems, "guest_phone: that phone number doesn't look right")
	}
	if in.GuestEmail != "" && !siteEmailRe.MatchString(in.GuestEmail) {
		problems = append(problems, "guest_email: that e-mail address doesn't look right")
	}
	if in.Pickup == "" || in.Dropoff == "" {
		problems = append(problems, "pickup: both the pick-up and the drop-off are needed")
	}
	if in.Passengers < 1 || in.Passengers > 50 {
		problems = append(problems, "passengers: 1 to 50 guests")
	}
	if in.Key == "" {
		problems = append(problems, "idempotency_key: required")
	}
	notice, allowed := h.svc.Profit.DeskRules(r.Context(), t.ID, p.ID)
	var svc *model.CatalogService
	for i := range services {
		if services[i].ID == in.ServiceID && (allowed == nil || allowed[services[i].ID]) {
			svc = &services[i]
		}
	}
	if svc == nil {
		problems = append(problems, "service_id: choose one of the business's services")
	}
	loc := siteZone(t, services)
	when, perr := time.ParseInLocation("2006-01-02 15:04", in.Date+" "+in.Time, loc)
	switch {
	case perr != nil:
		problems = append(problems, "date: the pick-up date and time are needed")
	case when.Before(time.Now().Add(-5 * time.Minute)):
		problems = append(problems, "date: that pick-up time has already passed")
	case notice > 0 && when.Before(time.Now().Add(time.Duration(notice)*time.Hour)):
		problems = append(problems, fmt.Sprintf("date: %s needs at least %d hours' notice for bookings made here; please call them for anything sooner", t.Name, notice))
	case when.After(time.Now().AddDate(1, 0, 7)):
		problems = append(problems, "date: bookings are taken up to a year ahead")
	}
	if len(problems) > 0 {
		httpx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": map[string]any{"code": "validation", "message": strings.Join(problems, "; "), "problems": problems}})
		return
	}

	ctx := r.Context()
	notes := "Booked by " + p.Name
	if in.Room != "" {
		notes += " (room/ref " + in.Room + ")"
	}
	if in.Notes != "" {
		notes = in.Notes + "; " + notes
	}
	item := model.ServiceItem{
		Vertical: svc.Vertical, PickupAddress: in.Pickup, DropoffAddress: in.Dropoff,
		PickupAt: when.Unix(), Passengers: in.Passengers, Notes: notes,
		Attributes:   map[string]string{"catalog_service_id": svc.ID},
		FlightNumber: in.FlightNumber, ClientReference: in.ClientReference, ChildSeat: in.ChildSeat,
		PaymentMethod: "partner account",
	}
	if in.Room != "" {
		item.Attributes["partner_ref"] = in.Room
	}
	// Where the car goes: the partner's own address when the guest leaves
	// from there, else the geocoder (best effort — no coordinates is fine).
	if in.FromHere && (p.Lat != 0 || p.Lng != 0) {
		item.PickupLat, item.PickupLng = p.Lat, p.Lng
	} else if g, err := h.svc.Geo.Geocode(ctx, in.Pickup); err == nil {
		item.PickupLat, item.PickupLng = g.Lat, g.Lng
	}
	if g, err := h.svc.Geo.Geocode(ctx, in.Dropoff); err == nil {
		item.DropoffLat, item.DropoffLng = g.Lat, g.Lng
	}
	sr, err := h.svc.Channels.CreateSourcedRequest(ctx, t.ID, p.ID, &domain.SourcedRequestInput{
		GuestName: in.GuestName, GuestPhone: in.GuestPhone, GuestEmail: in.GuestEmail,
		Items: []model.ServiceItem{item}, IdempotencyKey: "desk:" + in.Key,
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out := map[string]any{
		"request_id": sr.ID, "reference": deskRef(sr.ID), "state": string(sr.State),
		"monthly_account": p.BillToDesk,
	}
	// A retried or simultaneous submit returns the request already made: it
	// gets the booking already made, never a second one (0054). Every path
	// ends by reading the request's booking, so a caller that lost a race
	// at any step still reports the winner's booking.
	booked := func() bool {
		b, err := h.svc.Store.Bookings().ForRequest(ctx, t.ID, sr.ID)
		if err != nil {
			return false
		}
		out["booking_id"], out["state"] = b.ID, string(model.StateConfirmed)
		h.deskBookingTotals(ctx, t.ID, p.ID, b, out)
		return true
	}
	if !booked() {
		var q *model.Quote
		instant := false
		if sr.State == model.StateNew || sr.State == model.StateCapturing || sr.State == model.StateQuoting {
			if qq, inst, err := h.svc.Booking.QuoteRequest(ctx, t.ID, sr.ID); err == nil {
				q, instant = qq, inst
			}
		}
		if q == nil { // priced already, by an earlier or simultaneous submit
			if cur, err := h.svc.Store.Requests().Get(ctx, t.ID, sr.ID); err == nil && cur.State == model.StateAwaitingPayment {
				if qq, err := h.svc.Store.Quotes().LatestForRequest(ctx, t.ID, sr.ID); err == nil && qq != nil {
					q, instant = qq, true
				}
			}
		}
		if instant && q != nil {
			out["total_minor"], out["currency"], out["state"] = q.TotalMinor, q.Currency, string(model.StateAwaitingPayment)
			if p.BillToDesk {
				_, cerr := h.svc.Booking.Confirm(ctx, t.ID, q.ID)
				if !booked() && cerr != nil {
					out["confirm_error"] = "the booking could not be confirmed yet; the business will confirm it"
				}
			}
		}
		// A simultaneous submit may be part-way through confirming: give it
		// up to 2 s so every caller reports the same booking.
		for i := 0; i < 20 && p.BillToDesk && !booked(); i++ {
			cur, err := h.svc.Store.Requests().Get(ctx, t.ID, sr.ID)
			if err != nil || (cur.State != model.StateQuoting && cur.State != model.StateAwaitingPayment && cur.State != model.StateConfirmed) {
				break
			}
			select {
			case <-ctx.Done():
				i = 20
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

// deskBookingTotals adds the booking's price and whether it is on one of
// the partner's monthly statements. A ride confirmed after its month's
// statement was issued is billed separately (the business gets a
// channel.folio_accrual_blocked alert); the desk must say so, not claim it
// was added to the statement.
func (h *handlers) deskBookingTotals(ctx context.Context, tenantID, partnerID string, b *model.Booking, out map[string]any) {
	if q, err := h.svc.Store.Quotes().Get(ctx, tenantID, b.QuoteID); err == nil {
		out["total_minor"], out["currency"] = q.TotalMinor, q.Currency
	}
	on := false
	if folios, err := h.svc.Store.Folios().ListForPartner(ctx, tenantID, partnerID); err == nil {
		for _, f := range folios {
			for _, l := range f.Lines {
				if l.BookingID == b.ID {
					on = true
				}
			}
		}
	}
	out["on_statement"] = on
}

func deskRef(id string) string {
	ref := strings.ToUpper(id)
	if len(ref) > 8 {
		ref = ref[:8]
	}
	return ref
}

type partnerDeskRide struct {
	RequestID  string `json:"request_id"`
	Reference  string `json:"reference"`
	GuestName  string `json:"guest_name"`
	Room       string `json:"room,omitempty"`
	Pickup     string `json:"pickup"`
	Dropoff    string `json:"dropoff"`
	PickupAt   int64  `json:"pickup_at"`
	Passengers int    `json:"passengers"`
	Service    string `json:"service,omitempty"`
	TotalMinor int64  `json:"total_minor,omitempty"`
	Currency   string `json:"currency,omitempty"`
	// Status is one plain line for the desk: requested, priced, confirmed,
	// driver assigned, on the way, arrived, on board, completed, cancelled.
	Status    string `json:"status"`
	Driver    string `json:"driver,omitempty"`
	Vehicle   string `json:"vehicle,omitempty"`
	TrackURL  string `json:"track_url,omitempty"`
	CreatedAt string `json:"created_at"`
}

var deskAssignmentStatus = map[string]string{
	"ASSIGNED": "Driver assigned", "EN_ROUTE_TO_PICKUP": "Driver on the way",
	"ARRIVED": "Driver at pick-up", "PASSENGER_ON_BOARD": "Guest on board",
	"IN_TRIP": "Guest on board", "COMPLETED_TRIP": "Completed",
	"CANCELLED_TRIP": "Cancelled", "NO_SHOW": "Guest did not show",
}

var deskFarmInStatus = map[string]string{
	"created": "Confirmed, chauffeur company booking", "booking_created": "Confirmed with the chauffeur company",
	"trip_assigned": "Driver and car assigned", "settled": "Completed",
}

var deskRequestStatus = map[model.RequestState]string{
	model.StateNew: "Requested", model.StateCapturing: "Requested", model.StateQuoting: "Being priced",
	model.StateNegotiating: "Being priced", model.StateAwaitingPayment: "Priced, awaiting confirmation",
	model.StateConfirmed: "Confirmed",
}

func (h *handlers) partnerDeskRides(w http.ResponseWriter, r *http.Request) {
	t, p, services, err := h.partnerDeskData(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ctx := r.Context()
	list, err := h.svc.Store.Requests().ForSource(ctx, t.ID, p.ID, 100)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	names := map[string]string{}
	for _, s := range services {
		names[s.ID] = siteServiceName(s.Name)
	}
	// One query per table for the whole page (was a tenant-wide scan of
	// bookings and assignments plus a quote lookup per ride).
	reqIDs := make([]string, len(list))
	for i, sr := range list {
		reqIDs[i] = sr.ID
	}
	bookings, _ := h.svc.Store.Bookings().ForRequests(ctx, t.ID, reqIDs)
	byRequest := map[string]model.Booking{}
	bookingIDs := []string{}
	for _, b := range bookings {
		if b.SourcePartnerID == p.ID {
			byRequest[b.RequestID] = b
			bookingIDs = append(bookingIDs, b.ID)
		}
	}
	quotes, _ := h.svc.Store.Quotes().ForRequests(ctx, t.ID, reqIDs)
	quoteByID := map[string]model.Quote{}
	latestQuote := map[string]model.Quote{}
	for _, q := range quotes {
		quoteByID[q.ID] = q
		if prev, ok := latestQuote[q.RequestID]; !ok || q.Version > prev.Version {
			latestQuote[q.RequestID] = q
		}
	}
	assignments, _ := h.svc.Store.Dispatch().AssignmentsForBookings(ctx, t.ID, bookingIDs)
	byBooking := map[string]model.Assignment{}
	for _, a := range assignments {
		if prev, ok := byBooking[a.BookingID]; !ok || a.CreatedAt.After(prev.CreatedAt) {
			byBooking[a.BookingID] = a
		}
	}
	crew, _ := h.svc.Store.Dispatch().ListCrew(ctx, t.ID)
	fleet, _ := h.svc.Store.Dispatch().ListFleet(ctx, t.ID)
	crewName := make(map[string]string, len(crew))
	for _, c := range crew {
		crewName[c.ID] = c.FullName
	}
	fleetLabel := make(map[string]string, len(fleet))
	for _, f := range fleet {
		fleetLabel[f.ID] = f.Label
	}
	guests := map[string]string{}
	var farm map[string]*domain.FarmInDetail
	if h.svc.FarmIn != nil {
		keys := map[string][2]string{}
		for _, sr := range list {
			if _, ok := byRequest[sr.ID]; ok && len(sr.Items) > 0 {
				keys[sr.ID+"/"+sr.Items[0].ID] = [2]string{sr.ID, sr.Items[0].ID}
			}
		}
		farm = h.svc.FarmIn.DetailsForItems(t.ID, keys)
	}
	out := make([]partnerDeskRide, 0, len(list))
	for _, sr := range list {
		// The source listing carries request headers only; the trip lives on the items.
		if len(sr.Items) == 0 {
			if full, err := h.svc.Store.Requests().Get(ctx, t.ID, sr.ID); err == nil {
				sr = *full
			}
		}
		ride := partnerDeskRide{RequestID: sr.ID, Reference: deskRef(sr.ID),
			CreatedAt: sr.CreatedAt.UTC().Format(time.RFC3339)}
		if len(sr.Items) > 0 {
			it := sr.Items[0]
			ride.Pickup, ride.Dropoff, ride.PickupAt, ride.Passengers = it.PickupAddress, it.DropoffAddress, it.PickupAt, it.Passengers
			ride.Service = names[it.Attributes["catalog_service_id"]]
			ride.Room = it.Attributes["partner_ref"]
		}
		if n := domain.SourcedGuestName(&sr); n != "" {
			ride.GuestName = n // what the desk typed — never the business's client record
		} else if n, ok := guests[sr.ClientID]; ok {
			ride.GuestName = n
		} else if c, err := h.svc.Store.Clients().Get(ctx, t.ID, sr.ClientID); err == nil {
			guests[sr.ClientID], ride.GuestName = c.FullName, c.FullName
		}
		ride.Status = deskRequestStatus[sr.State]
		if ride.Status == "" {
			ride.Status = strings.ToLower(strings.ReplaceAll(string(sr.State), "_", " "))
		}
		if b, ok := byRequest[sr.ID]; ok {
			if q, ok := quoteByID[b.QuoteID]; ok {
				ride.TotalMinor, ride.Currency = q.TotalMinor, q.Currency
			}
			// Handed to a chauffeur company on LiveryOS: its progress, and the car once assigned.
			if len(sr.Items) > 0 {
				if d, ok := farm[sr.ID+"/"+sr.Items[0].ID]; ok {
					if s := deskFarmInStatus[d.Status]; s != "" {
						ride.Status = s
					}
					ride.Vehicle = d.VehiclePlate
				}
			}
			if a, ok := byBooking[b.ID]; ok {
				if s := deskAssignmentStatus[a.Status]; s != "" {
					ride.Status = s
				}
				if n, ok := crewName[a.CrewMemberID]; ok {
					ride.Driver = n
				}
				if l, ok := fleetLabel[a.FleetResourceID]; ok {
					ride.Vehicle = l
				}
				ride.TrackURL = "/track?token=" + h.svc.Trips.ClientTokenFor(t.ID, a.ID)
			}
		} else if q, ok := latestQuote[sr.ID]; ok {
			ride.TotalMinor, ride.Currency = q.TotalMinor, q.Currency
		}
		out = append(out, ride)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *handlers) partnerDeskStatements(w http.ResponseWriter, r *http.Request) {
	t, p, _, err := h.partnerDeskData(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	folios, err := h.svc.Folios.PortalFolios(r.Context(), t.ID, p.ID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	type statement struct {
		domain.PortalFolio
		PayURL string `json:"pay_url,omitempty"`
		// References: booking id → the ride reference the desk sees under Rides.
		References map[string]string `json:"references,omitempty"`
	}
	refs := map[string]string{}
	if bookings, err := h.svc.Store.Bookings().List(r.Context(), t.ID); err == nil {
		for _, b := range bookings {
			if b.SourcePartnerID == p.ID {
				refs[b.ID] = deskRef(b.RequestID)
			}
		}
	}
	out := make([]statement, 0, len(folios))
	for _, f := range folios {
		s := statement{PortalFolio: f, References: map[string]string{}}
		for _, l := range f.Lines {
			if ref, ok := refs[l.BookingID]; ok {
				s.References[l.BookingID] = ref
			}
		}
		if f.State == model.FolioIssued && f.OutstandingMinor > 0 {
			s.PayURL = h.svc.Folios.PayURL(t.ID, f.ID)
		}
		out = append(out, s)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"monthly_account": p.BillToDesk, "statements": out,
		"note": fmt.Sprintf("Rides booked by %s are added to the month's statement when confirmed; the statement is issued at the end of the month.", p.Name),
	})
}

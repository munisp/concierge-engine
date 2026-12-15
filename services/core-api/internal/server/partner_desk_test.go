package server_test

// Partner desk over HTTP: a hotel on a monthly account books a car for a
// guest (confirmed with no card, on the month's statement), sees the ride
// with its driver and tracking link, and the passenger's tracking view
// carries the map data. A partner without a monthly account gets a quote
// only. Tenant credentials can't use the desk, and bad input is refused.

import (
	"net/http"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func deskPartner(t *testing.T, env *testEnv, name string, monthly bool, lat, lng float64) (model.Partner, string) {
	t.Helper()
	var p model.Partner
	env.do("POST", "/v1/partners", env.tenantID, map[string]any{
		"name": name, "verticals": []string{"ground"}, "payout_rail": "MANUAL", "status": "VETTED",
		"lat": lat, "lng": lng,
	}, http.StatusCreated, &p)
	env.do("PUT", "/v1/partners/"+p.ID+"/kind", env.tenantID, map[string]any{"kind": "hotel"}, http.StatusOK, nil)
	if monthly {
		env.do("PUT", "/v1/partners/"+p.ID+"/bill-to-desk", env.tenantID, map[string]any{"enabled": true}, http.StatusOK, nil)
	}
	var key struct {
		Secret string `json:"secret"`
	}
	env.do("POST", "/v1/partners/"+p.ID+"/keys", env.tenantID, map[string]string{"name": "desk"}, http.StatusCreated, &key)
	return p, key.Secret
}

func TestPartnerDeskMonthlyAccount(t *testing.T) {
	env, svc := siteEnvWithService(t)
	hotel, secret := deskPartner(t, env, "Hotel Avenida Palace", true, 38.7155, -9.1415)

	var me struct {
		PartnerName    string `json:"partner_name"`
		Kind           string `json:"kind"`
		MonthlyAccount bool   `json:"monthly_account"`
		HasLocation    bool   `json:"has_location"`
		TimeZone       string `json:"time_zone"`
		Services       []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			From int64  `json:"from_minor"`
		} `json:"services"`
	}
	env.doBearer("GET", "/v1/partner/me", secret, nil, http.StatusOK, &me)
	if me.PartnerName != hotel.Name || me.Kind != "hotel" || !me.MonthlyAccount || !me.HasLocation ||
		me.TimeZone != "Europe/Lisbon" || len(me.Services) != 1 || me.Services[0].Name != "Airport Transfer" || me.Services[0].From != 7500 {
		t.Fatalf("me: %+v", me)
	}

	lisbon, _ := time.LoadLocation("Europe/Lisbon")
	day := time.Now().In(lisbon).AddDate(0, 0, 3).Format("2006-01-02")
	booking := map[string]any{
		"guest_name": "Sophie Laurent", "guest_phone": "+33 6 12 34 56 78", "room": "412",
		"from_here": true, "dropoff": "Lisbon Airport, Terminal 1", "date": day, "time": "07:30",
		"passengers": 2, "service_id": svc.ID, "notes": "Two large cases", "idempotency_key": "desk-1",
	}
	var made struct {
		RequestID      string `json:"request_id"`
		Reference      string `json:"reference"`
		State          string `json:"state"`
		BookingID      string `json:"booking_id"`
		TotalMinor     int64  `json:"total_minor"`
		Currency       string `json:"currency"`
		MonthlyAccount bool   `json:"monthly_account"`
	}
	env.doBearer("POST", "/v1/partner/bookings", secret, booking, http.StatusCreated, &made)
	if made.State != "CONFIRMED" || made.BookingID == "" || made.TotalMinor != 7500 || made.Currency != "EUR" ||
		!made.MonthlyAccount || len(made.Reference) != 8 {
		t.Fatalf("booked: %+v", made)
	}

	// A double submit books once.
	var again struct {
		RequestID string `json:"request_id"`
		BookingID string `json:"booking_id"`
	}
	env.doBearer("POST", "/v1/partner/bookings", secret, booking, http.StatusCreated, &again)
	if again.RequestID != made.RequestID || again.BookingID != made.BookingID {
		t.Fatalf("replay: %+v", again)
	}

	// The request leaves from the hotel at 07:30 Lisbon time, tagged with the room.
	var sr model.ServiceRequest
	env.do("GET", "/v1/requests/"+made.RequestID, env.tenantID, nil, http.StatusOK, &sr)
	it := sr.Items[0]
	if it.PickupAddress != hotel.Name || it.PickupLat != 38.7155 || it.DropoffLat == 0 ||
		time.Unix(it.PickupAt, 0).In(lisbon).Format("15:04") != "07:30" || it.Attributes["partner_ref"] != "412" ||
		sr.SourcePartnerID != hotel.ID || sr.SourceKind != "hotel" {
		t.Fatalf("request: %+v", sr)
	}

	// The month's statement already holds the ride.
	var st struct {
		MonthlyAccount bool `json:"monthly_account"`
		Statements     []struct {
			State      string `json:"state"`
			TotalMinor int64  `json:"total_minor"`
			Currency   string `json:"currency"`
			PayURL     string `json:"pay_url"`
		} `json:"statements"`
	}
	env.doBearer("GET", "/v1/partner/statements", secret, nil, http.StatusOK, &st)
	if !st.MonthlyAccount || len(st.Statements) != 1 || st.Statements[0].State != "OPEN" ||
		st.Statements[0].TotalMinor != 7500 || st.Statements[0].PayURL != "" {
		t.Fatalf("statements: %+v", st)
	}

	// The desk sees the ride; once a car is assigned, the driver and a tracking link.
	type ride struct {
		GuestName string `json:"guest_name"`
		Room      string `json:"room"`
		Status    string `json:"status"`
		Service   string `json:"service"`
		Vehicle   string `json:"vehicle"`
		TrackURL  string `json:"track_url"`
	}
	var rides []ride
	env.doBearer("GET", "/v1/partner/rides", secret, nil, http.StatusOK, &rides)
	if len(rides) != 1 || rides[0].GuestName != "Sophie Laurent" || rides[0].Status != "Confirmed" ||
		rides[0].Room != "412" || rides[0].Service != "Airport Transfer" || rides[0].TrackURL != "" {
		t.Fatalf("rides: %+v", rides)
	}
	assignmentID := assignFleet58(t, env, made.BookingID)
	env.doBearer("GET", "/v1/partner/rides", secret, nil, http.StatusOK, &rides)
	if rides[0].Status != "Driver assigned" || rides[0].Vehicle == "" || rides[0].TrackURL == "" {
		t.Fatalf("assigned ride: %+v", rides[0])
	}

	// The passenger's map: pick-up point from the hotel, distance once the car reports.
	trackToken := env.svc.Trips.ClientTokenFor(env.tenantID, assignmentID)
	var tv struct {
		PickupPoint *struct{ Lat, Lng float64 } `json:"pickup_point"`
		DistanceKm  *float64                    `json:"distance_km"`
		EtaMinutes  *float64                    `json:"eta_minutes"`
	}
	env.doBearer("GET", "/v1/track/"+trackToken, "", nil, http.StatusOK, &tv)
	if tv.PickupPoint == nil || tv.PickupPoint.Lat != 38.7155 || tv.DistanceKm != nil {
		t.Fatalf("track before position: %+v", tv)
	}
	tripToken := env.svc.Trips.TokenFor(env.tenantID, assignmentID)
	env.doBearer("POST", "/v1/trips/"+tripToken+"/geostamps", "",
		map[string]any{"kind": "PING", "lat": 38.7300, "lng": -9.1500}, http.StatusCreated, nil)
	env.doBearer("GET", "/v1/track/"+trackToken, "", nil, http.StatusOK, &tv)
	if tv.DistanceKm == nil || *tv.DistanceKm < 1.5 || *tv.DistanceKm > 2.0 || tv.EtaMinutes != nil {
		t.Fatalf("track with position: %+v", tv)
	}
}

func TestPartnerDeskQuoteOnlyAndGuards(t *testing.T) {
	env, svc := siteEnvWithService(t)
	_, secret := deskPartner(t, env, "Rota Viagens", false, 0, 0)
	lisbon, _ := time.LoadLocation("Europe/Lisbon")
	day := time.Now().In(lisbon).AddDate(0, 0, 2).Format("2006-01-02")
	ok := map[string]any{
		"guest_name": "Marco Rossi", "guest_email": "marco@example.com", "pickup": "Lisbon Airport",
		"dropoff": "Hotel Tivoli, Lisbon", "date": day, "time": "16:00", "passengers": 1,
		"service_id": svc.ID, "idempotency_key": "rv-1",
	}
	var made struct {
		State     string `json:"state"`
		BookingID string `json:"booking_id"`
		Total     int64  `json:"total_minor"`
	}
	env.doBearer("POST", "/v1/partner/bookings", secret, ok, http.StatusCreated, &made)
	if made.State != "AWAITING_PAYMENT" || made.BookingID != "" || made.Total != 7500 {
		t.Fatalf("quote only: %+v", made)
	}

	bad := func(change map[string]any) {
		t.Helper()
		body := map[string]any{}
		for k, v := range ok {
			body[k] = v
		}
		for k, v := range change {
			body[k] = v
		}
		env.doBearer("POST", "/v1/partner/bookings", secret, body, http.StatusUnprocessableEntity, nil)
	}
	bad(map[string]any{"guest_name": ""})
	bad(map[string]any{"guest_email": "", "guest_phone": ""})
	bad(map[string]any{"guest_phone": "call me"})
	bad(map[string]any{"service_id": "nope"})
	bad(map[string]any{"date": "2020-01-01"})
	bad(map[string]any{"passengers": 0})
	bad(map[string]any{"dropoff": ""})
	bad(map[string]any{"idempotency_key": ""})

	// The desk is for partner credentials only.
	env.do("GET", "/v1/partner/me", env.tenantID, nil, http.StatusForbidden, nil)
	env.do("POST", "/v1/partner/bookings", env.tenantID, ok, http.StatusForbidden, nil)
}

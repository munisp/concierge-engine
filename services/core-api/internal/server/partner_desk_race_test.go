package server_test

// Simultaneous submits of one desk booking (double-click + network retry)
// make one request, ONE booking and one statement line; every caller gets
// that same booking back. (Test round 2, 15 Dec 2026: 8 racing submits made
// up to 7 bookings, each billed to the hotel.) Also: a partner never sees
// the business's stored name for a guest phone, and the desk says so when
// a ride lands after its month's statement was issued.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestPartnerDeskSimultaneousSubmits(t *testing.T) {
	env, svc := siteEnvWithService(t)
	_, secret := deskPartner(t, env, "Hotel Race", true, 38.7155, -9.1415)
	lisbon, _ := time.LoadLocation("Europe/Lisbon")
	body, _ := json.Marshal(map[string]any{
		"guest_name": "Race Guest", "guest_phone": "+351910000099", "from_here": true,
		"dropoff": "Lisbon Airport", "date": time.Now().In(lisbon).AddDate(0, 0, 4).Format("2006-01-02"),
		"time": "08:00", "passengers": 1, "service_id": svc.ID, "idempotency_key": "race-1",
	})
	type res struct {
		code      int
		requestID string
		bookingID string
	}
	out := make([]res, 8)
	var wg sync.WaitGroup
	for i := range out {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req, _ := http.NewRequest("POST", env.server.URL+"/v1/partner/bookings", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+secret)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			var m struct {
				RequestID string `json:"request_id"`
				BookingID string `json:"booking_id"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&m)
			out[i] = res{resp.StatusCode, m.RequestID, m.BookingID}
		}(i)
	}
	wg.Wait()
	for _, r := range out {
		if r.code != http.StatusCreated || r.requestID != out[0].requestID || r.bookingID == "" || r.bookingID != out[0].bookingID {
			t.Fatalf("racing submits: %+v", out)
		}
	}
	var bookings []model.Booking
	env.do("GET", "/v1/bookings", env.tenantID, nil, http.StatusOK, &bookings)
	n := 0
	for _, b := range bookings {
		if b.RequestID == out[0].requestID {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("bookings for the request: %d", n)
	}
	var st struct {
		Statements []struct {
			Lines []struct {
				BookingID string `json:"booking_id"`
			} `json:"lines"`
		} `json:"statements"`
	}
	env.doBearer("GET", "/v1/partner/statements", secret, nil, http.StatusOK, &st)
	if len(st.Statements) != 1 || len(st.Statements[0].Lines) != 1 {
		t.Fatalf("statement lines: %+v", st)
	}
}

func TestPartnerDeskGuestNamePrivacyAndLateRide(t *testing.T) {
	env, svc := siteEnvWithService(t)
	a, secretA := deskPartner(t, env, "Hotel A", true, 38.7155, -9.1415)
	_, secretB := deskPartner(t, env, "Agency B", true, 38.7155, -9.1415)
	lisbon, _ := time.LoadLocation("Europe/Lisbon")
	day := time.Now().In(lisbon).AddDate(0, 0, 5).Format("2006-01-02")
	book := func(secret, name, key string) map[string]any {
		var m map[string]any
		env.doBearer("POST", "/v1/partner/bookings", secret, map[string]any{
			"guest_name": name, "guest_phone": "+351910000077", "from_here": true, "dropoff": "Lisbon Airport",
			"date": day, "time": "09:00", "passengers": 1, "service_id": svc.ID, "idempotency_key": key,
		}, http.StatusCreated, &m)
		return m
	}
	book(secretB, "Hidden Guest Of B", "b-1")
	made := book(secretA, "Name Typed By A", "a-1")
	if made["on_statement"] != true {
		t.Fatalf("first ride should be on the open statement: %+v", made)
	}
	var rides []struct {
		RequestID string `json:"request_id"`
		GuestName string `json:"guest_name"`
	}
	env.doBearer("GET", "/v1/partner/rides", secretA, nil, http.StatusOK, &rides)
	if len(rides) != 1 || rides[0].GuestName != "Name Typed By A" {
		t.Fatalf("A's rides leak another party's guest name: %+v", rides)
	}
	var st struct {
		Statements []struct {
			Period   string `json:"period"`
			Currency string `json:"currency"`
			Lines    []struct {
				GuestName string `json:"guest_name"`
			} `json:"lines"`
		} `json:"statements"`
	}
	env.doBearer("GET", "/v1/partner/statements", secretA, nil, http.StatusOK, &st)
	if len(st.Statements) != 1 || st.Statements[0].Lines[0].GuestName != "Name Typed By A" {
		t.Fatalf("A's statement leaks another party's guest name: %+v", st)
	}
	// Issue the month early, then book again: confirmed, but not on a
	// statement — and the desk is told so.
	env.do("POST", "/v1/partners/"+a.ID+"/folios/"+st.Statements[0].Period+"/"+st.Statements[0].Currency+"/issue", env.tenantID, nil, http.StatusOK, nil)
	late := book(secretA, "Late Guest", "a-2")
	if late["state"] != "CONFIRMED" || late["on_statement"] != false {
		t.Fatalf("late ride: %+v", late)
	}
}

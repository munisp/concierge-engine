package domain

// DDPortugal fleet release: records and alerts, checks when assigning, shifts and limits, trip times,
// punctuality, utilisation and the calendar.

import (
	"context"
	"strings"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestFleet(t *testing.T) {
	now := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	s := testServices(t, Deps{TripSecret: "test-secret", Now: func() time.Time { return now }})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	rr, _ := s.Clients.Resolve(ctx, tenantID, "+351913330001", "", "Fleet Client")
	car := &model.FleetResource{ID: NewID(), TenantID: tenantID, Kind: "sedan", Label: "Mercedes E-Class", Active: true}
	crew := &model.CrewMember{ID: NewID(), TenantID: tenantID, FullName: "Rui Tavares", Active: true, Vetted: true}
	if err := s.Store.Dispatch().AddFleetResource(ctx, car); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.Dispatch().AddCrewMember(ctx, crew); err != nil {
		t.Fatal(err)
	}
	job := func(at time.Time) (*model.Assignment, error) {
		sr, err := s.Booking.CreateRequest(ctx, &model.ServiceRequest{TenantID: tenantID, ClientID: rr.Client.ID, IdempotencyKey: "fl-" + NewID()[:8],
			Items: []model.ServiceItem{{Vertical: "CHAUFFEUR_POINT_TO_POINT", PickupAddress: "Hotel Avenida", DropoffAddress: "Lisbon Airport",
				PickupAt: at.Unix(), Passengers: 2, VehicleClass: "sedan"}}})
		if err != nil {
			t.Fatal(err)
		}
		b := &model.Booking{ID: NewID(), TenantID: tenantID, RequestID: sr.ID, State: "CONFIRMED", CreatedAt: now}
		if err := s.Store.Bookings().Create(ctx, b); err != nil {
			t.Fatal(err)
		}
		return s.Dispatch.Assign(ctx, &model.Assignment{TenantID: tenantID, BookingID: b.ID, FleetResourceID: car.ID, CrewMemberID: crew.ID,
			StartAt: at, EndAt: at.Add(2 * time.Hour)})
	}

	// Records: insurance needs an expiry; unknown kinds and subjects refused.
	if _, err := s.Fleet.AddRecord(ctx, model.FleetRecord{TenantID: tenantID, SubjectKind: "vehicle", SubjectID: car.ID, Kind: "insurance"}); err == nil {
		t.Fatal("insurance without expiry accepted")
	}
	if _, err := s.Fleet.AddRecord(ctx, model.FleetRecord{TenantID: tenantID, SubjectKind: "vehicle", SubjectID: "nope", Kind: "service"}); err == nil {
		t.Fatal("unknown vehicle accepted")
	}
	ins, err := s.Fleet.AddRecord(ctx, model.FleetRecord{TenantID: tenantID, SubjectKind: "vehicle", SubjectID: car.ID, Kind: "insurance",
		Reference: "AP-2291", ExpiresAt: now.AddDate(0, 0, 10)})
	if err != nil {
		t.Fatal(err)
	}
	alerts, _ := s.Fleet.Alerts(ctx, tenantID)
	var insAlert *model.FleetAlert
	for i := range alerts {
		if alerts[i].Kind == "insurance" {
			insAlert = &alerts[i]
		}
	}
	if insAlert == nil || insAlert.State != "due_soon" || insAlert.Days != 10 {
		t.Fatalf("insurance due in 10 days: %+v", insAlert)
	}

	// Assigning a trip after the insurance expires warns (default) or blocks.
	a1, err := job(now.AddDate(0, 0, 12))
	if err != nil || len(a1.Warnings) != 1 || !strings.Contains(a1.Warnings[0], "insurance expires") {
		t.Fatalf("warning expected: %+v %v", a1, err)
	}
	st, _ := s.Fleet.Settings(ctx, tenantID)
	st.GateMode = "block"
	if _, err := s.Fleet.PutSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := job(now.AddDate(0, 0, 13)); err == nil || !strings.Contains(err.Error(), "insurance") {
		t.Fatalf("block expected: %v", err)
	}
	// A renewal supersedes the old record.
	if _, err := s.Fleet.AddRecord(ctx, model.FleetRecord{TenantID: tenantID, SubjectKind: "vehicle", SubjectID: car.ID, Kind: "insurance",
		ExpiresAt: now.AddDate(1, 0, 0)}); err != nil {
		t.Fatal(err)
	}
	if _, err := job(now.AddDate(0, 0, 13)); err != nil {
		t.Fatalf("renewed: %v", err)
	}
	_ = ins

	// Time off the road and leave.
	if _, err := s.Fleet.AddRecord(ctx, model.FleetRecord{TenantID: tenantID, SubjectKind: "vehicle", SubjectID: car.ID, Kind: "repair",
		Downtime: true, StartAt: now.AddDate(0, 0, 3), EndAt: now.AddDate(0, 0, 4)}); err != nil {
		t.Fatal(err)
	}
	if _, err := job(now.AddDate(0, 0, 3).Add(2 * time.Hour)); err == nil || !strings.Contains(err.Error(), "off the road") {
		t.Fatalf("downtime block: %v", err)
	}
	if _, err := s.Fleet.AddShifts(ctx, model.Shift{TenantID: tenantID, CrewID: crew.ID, Kind: "leave", StartAt: now.AddDate(0, 0, 5), EndAt: now.AddDate(0, 0, 6)}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := job(now.AddDate(0, 0, 5).Add(3 * time.Hour)); err == nil || !strings.Contains(err.Error(), "leave") {
		t.Fatalf("leave block: %v", err)
	}

	// Shifts repeat weekly; working limits.
	sh, err := s.Fleet.AddShifts(ctx, model.Shift{TenantID: tenantID, CrewID: crew.ID, Kind: "shift", StartAt: now.AddDate(0, 0, 1), EndAt: now.AddDate(0, 0, 1).Add(10 * time.Hour)}, 2)
	if err != nil || len(sh) != 3 || !sh[2].StartAt.Equal(now.AddDate(0, 0, 15)) {
		t.Fatalf("repeat: %+v %v", sh, err)
	}
	st.RequireShift, st.MaxDayHours = true, 3
	if _, err := s.Fleet.PutSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	day1 := now.AddDate(0, 0, 1)
	if _, err := job(day1.Add(time.Hour)); err != nil {
		t.Fatalf("inside the shift: %v", err)
	}
	if _, err := job(day1.Add(4 * time.Hour)); err == nil || !strings.Contains(err.Error(), "hours that day") {
		t.Fatalf("day limit: %v", err)
	}
	if _, err := job(day1.Add(14 * time.Hour)); err == nil || !strings.Contains(err.Error(), "outside the chauffeur's shifts") {
		t.Fatalf("outside shift: %v", err)
	}
	st.GateMode, st.RequireShift, st.MaxDayHours = "warn", false, 0
	st.AutoWaitingExtra = true
	if _, err := s.Fleet.PutSettings(ctx, st); err != nil {
		t.Fatal(err)
	}

	// Trip times: arrive 7 min late, guest boards 63 min after arrival; waiting charged after the free hour.
	ps, _ := s.Profit.Settings(ctx, tenantID)
	for i := range ps.ExtraRates {
		if ps.ExtraRates[i].Key == "waiting" {
			ps.ExtraRates[i].UnitMinor, ps.ExtraRates[i].FreeUnits = 50, 60
		}
	}
	if _, err := s.Profit.PutSettings(ctx, ps); err != nil {
		t.Fatal(err)
	}
	pick := now.Add(2 * time.Hour)
	a2, err := job(pick)
	if err != nil {
		t.Fatal(err)
	}
	tok := s.Trips.TokenFor(tenantID, a2.ID)
	step := func(at time.Time, status string) {
		now = at
		if err := s.Trips.Advance(ctx, tok, status); err != nil {
			t.Fatalf("%s: %v", status, err)
		}
	}
	step(pick.Add(-30*time.Minute), "EN_ROUTE_TO_PICKUP")
	step(pick.Add(7*time.Minute), "ARRIVED")
	step(pick.Add(70*time.Minute), "PASSENGER_ON_BOARD")
	step(pick.Add(110*time.Minute), "IN_TRIP")
	step(pick.Add(115*time.Minute), "COMPLETED_TRIP")
	if _, err := s.Fleet.Report(ctx, tenantID, a2.ID, "exception", "traffic", "IC19 closed", "chauffeur"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Fleet.Report(ctx, tenantID, a2.ID, "exception", "aliens", "", "chauffeur"); err == nil {
		t.Fatal("unknown problem kind accepted")
	}
	if _, err := s.Fleet.Report(ctx, tenantID, a2.ID, "distance", "23.46", "", "staff@example.com"); err != nil {
		t.Fatal(err)
	}
	act, err := s.Fleet.Actuals(ctx, tenantID, a2.ID)
	if err != nil || act.LateMinutes != 7 || act.OnTime == nil || *act.OnTime || act.WaitingMinutes != 63 || act.TripMinutes != 45 ||
		act.DistanceKm != 23.5 || len(act.Exceptions) != 1 {
		t.Fatalf("actuals: %+v %v", act, err)
	}
	money, _ := s.Store.Money().List(ctx, tenantID, a2.BookingID)
	if len(money) != 1 || money[0].Category != "waiting" || money[0].AmountMinor != 150 {
		t.Fatalf("waiting charge (3 min over the free hour x 0.50): %+v", money)
	}

	from, to := now.AddDate(0, 0, -1), now.AddDate(0, 0, 30)
	pu, _ := s.Fleet.Punctuality(ctx, tenantID, from, to)
	if len(pu) != 1 || pu[0].Trips != 1 || pu[0].Late != 1 || pu[0].AvgLateMinutes != 7 || pu[0].Exceptions != 1 {
		t.Fatalf("punctuality: %+v", pu)
	}
	ut, _ := s.Fleet.Utilisation(ctx, tenantID, from, to)
	if len(ut) != 1 || ut[0].Trips < 3 || ut[0].DowntimeHours != 24 || ut[0].UtilisationPct <= 0 {
		t.Fatalf("utilisation: %+v", ut)
	}
	hr, _ := s.Fleet.Hours(ctx, tenantID, from, to)
	if len(hr) == 0 || hr[0].ShiftHours == 0 {
		t.Fatalf("hours: %+v", hr)
	}
	cal, err := s.Fleet.Calendar(ctx, tenantID, now.AddDate(0, 0, -1), now.AddDate(0, 0, 7))
	kinds := map[string]bool{}
	for _, b := range cal.Blocks {
		kinds[b.Kind] = true
	}
	if err != nil || len(cal.Rows) != 2 || !kinds["job"] || !kinds["shift"] || !kinds["downtime"] || !kinds["leave"] {
		t.Fatalf("calendar: %v %v", kinds, err)
	}
}

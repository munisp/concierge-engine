package domain

// DDPortugal FLT-01/02/06, DSP-02 and NFR-04: vehicle seats and features, which vehicles a chauffeur may
// drive, the job e-mail to the chauffeur, guest reviews in the chauffeur report, and the audit log.

import (
	"context"
	"strings"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/tenantctx"
)

func TestFleetDetailsJobMailReviewsAudit(t *testing.T) {
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	url, sent := fakeMail(t)
	s := testServices(t, Deps{EmailURL: url, SyncNotices: true, TripSecret: "test-secret", Now: func() time.Time { return now }})
	ctx := tenantctx.WithActor(context.Background(), "dispatcher@ddp.example")
	tenantID := seedTenant(t, s)
	if _, err := s.Notices.PutSettings(ctx, &model.NoticeSettings{TenantID: tenantID, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	rr, _ := s.Clients.Resolve(ctx, tenantID, "+351913330002", "", "Details Client")
	van := &model.FleetResource{ID: NewID(), TenantID: tenantID, Kind: "van", Label: "V-Class", Active: true}
	car := &model.FleetResource{ID: NewID(), TenantID: tenantID, Kind: "sedan", Label: "E-Class", Active: true}
	crew := &model.CrewMember{ID: NewID(), TenantID: tenantID, FullName: "Rui Tavares", Active: true, Vetted: true}
	for _, f := range []*model.FleetResource{van, car} {
		if err := s.Store.Dispatch().AddFleetResource(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Store.Dispatch().AddCrewMember(ctx, crew); err != nil {
		t.Fatal(err)
	}

	// FLT-01: seats and features, with checks.
	if err := s.Dispatch.SetFleetDetails(ctx, tenantID, car.ID, -1, nil); err == nil {
		t.Fatal("negative seats accepted")
	}
	if err := s.Dispatch.SetFleetDetails(ctx, tenantID, car.ID, 3, []string{"WiFi", " wifi ", strings.Repeat("x", 41)}); err == nil {
		t.Fatal("feature over 40 characters accepted")
	}
	if err := s.Dispatch.SetFleetDetails(ctx, tenantID, car.ID, 3, []string{"WiFi", " wifi "}); err != nil {
		t.Fatal(err)
	}
	if err := s.Dispatch.SetFleetDetails(ctx, tenantID, van.ID, 7, []string{"child seat"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Dispatch.SetFleetDetails(ctx, "other-tenant", car.ID, 3, nil); err == nil {
		t.Fatal("another business's vehicle changed")
	}
	fl, _ := s.Store.Dispatch().ListFleet(ctx, tenantID)
	for _, f := range fl {
		if f.ID == car.ID && (f.Capacity != 3 || len(f.Features) != 1 || f.Features[0] != "wifi") {
			t.Fatalf("car details: %+v", f)
		}
	}

	// FLT-02 + DSP-02: e-mail and vehicles the chauffeur may drive.
	if err := s.Dispatch.SetCrewDetails(ctx, tenantID, crew.ID, "not mail", nil); err == nil {
		t.Fatal("bad e-mail accepted")
	}
	if err := s.Dispatch.SetCrewDetails(ctx, tenantID, crew.ID, "rui@ddp.example", []string{"nope"}); err == nil {
		t.Fatal("unknown vehicle accepted")
	}
	if err := s.Dispatch.SetCrewDetails(ctx, tenantID, crew.ID, "rui@ddp.example", []string{van.ID}); err != nil {
		t.Fatal(err)
	}

	job := func(at time.Time, pax int, childSeat, vehicle string) (*model.Assignment, error) {
		sr, err := s.Booking.CreateRequest(ctx, &model.ServiceRequest{TenantID: tenantID, ClientID: rr.Client.ID, IdempotencyKey: "fd-" + NewID()[:8],
			Items: []model.ServiceItem{{Vertical: "CHAUFFEUR_POINT_TO_POINT", PickupAddress: "Hotel Avenida", DropoffAddress: "Lisbon Airport",
				PickupAt: at.Unix(), Passengers: pax, VehicleClass: "sedan", ChildSeat: childSeat}}})
		if err != nil {
			t.Fatal(err)
		}
		b := &model.Booking{ID: NewID(), TenantID: tenantID, RequestID: sr.ID, State: "CONFIRMED", CreatedAt: now}
		if err := s.Store.Bookings().Create(ctx, b); err != nil {
			t.Fatal(err)
		}
		return s.Dispatch.Assign(ctx, &model.Assignment{TenantID: tenantID, BookingID: b.ID, FleetResourceID: vehicle, CrewMemberID: crew.ID,
			StartAt: at, EndAt: at.Add(2 * time.Hour)})
	}
	has := func(ws []string, part string) bool {
		for _, w := range ws {
			if strings.Contains(w, part) {
				return true
			}
		}
		return false
	}
	a1, err := job(now.Add(24*time.Hour), 4, "1 booster seat", car.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !has(a1.Warnings, "seats 3") || !has(a1.Warnings, "child seat") || !has(a1.Warnings, "not cleared") {
		t.Fatalf("seat, child-seat and permission warnings expected: %v", a1.Warnings)
	}
	a2, err := job(now.Add(48*time.Hour), 4, "1 booster seat", van.ID)
	if err != nil || len(a2.Warnings) != 0 {
		t.Fatalf("van fits: %v %v", a2.Warnings, err)
	}
	st, _ := s.Fleet.Settings(ctx, tenantID)
	st.GateMode = "block"
	if _, err := s.Fleet.PutSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := job(now.Add(72*time.Hour), 5, "", car.ID); err == nil {
		t.Fatal("too many passengers not blocked in block mode")
	}

	// DSP-02: the chauffeur gets each job by e-mail with the link to the job page; the guest gets nothing here.
	jobs := 0
	for _, m := range sent() {
		if strings.HasPrefix(m.Subject, "New job") {
			jobs++
			if m.To != "rui@ddp.example" || !strings.Contains(m.Body, "/chauffeur?token=") || !strings.Contains(m.Body, "Lisbon Airport") {
				t.Fatalf("job e-mail: %+v", m)
			}
		}
	}
	if jobs != 2 {
		t.Fatalf("two job e-mails expected, got %d: %+v", jobs, sent())
	}

	// FLT-06: guest reviews land in the chauffeur report.
	if _, err := s.SubmitReview(ctx, tenantID, rr.Client.ID, a1.ID, 4, "Lovely", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SubmitReview(ctx, tenantID, rr.Client.ID, a2.ID, 5, "", false); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Fleet.Punctuality(ctx, tenantID, now, now.AddDate(0, 0, 7))
	if err != nil || len(rows) != 1 || rows[0].Reviews != 2 || rows[0].AvgRating != 4.5 {
		t.Fatalf("reviews in the report: %+v %v", rows, err)
	}

	// NFR-04: assignments and booking changes are in the audit log, with who did them.
	log, _ := s.Audit.List(ctx, tenantID, 500)
	seen := map[string]bool{}
	for _, e := range log {
		if e.Actor == "dispatcher@ddp.example" {
			seen[e.Action] = true
		}
	}
	for _, want := range []string{"chauffeur.assigned", "request.created"} {
		if !seen[want] {
			t.Fatalf("audit log lacks %s: %v", want, seen)
		}
	}
}

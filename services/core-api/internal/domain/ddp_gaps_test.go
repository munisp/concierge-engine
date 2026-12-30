package domain

// DDPortugal gaps (2026-12-30): disputed statements (FIN-06), changing a confirmed booking (BKG-03) and the
// on-the-way / arrived / booking-updated e-mails (TRK-05).

import (
	"context"
	"strings"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestFolioDispute(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	_, f := deskPartner67(t, s, tenantID, "Dispute Hotel", "+31695557099", "dis-a", 40*24*time.Hour)

	if _, err := s.Folios.OpenDispute(ctx, tenantID, f.ID, "fin@x", 3000, ""); err == nil {
		t.Fatal("dispute without a reason accepted")
	}
	if _, err := s.Folios.OpenDispute(ctx, tenantID, f.ID, "fin@x", 1_000_000, "too much"); err == nil {
		t.Fatal("dispute above the balance accepted")
	}
	d, err := s.Folios.OpenDispute(ctx, tenantID, f.ID, "fin@x", 3000, "guest says the transfer was cancelled")
	if err != nil || !d.Disputed || len(d.Disputes) != 1 {
		t.Fatalf("open dispute: %+v %v", d, err)
	}
	if _, err := s.Folios.OpenDispute(ctx, tenantID, f.ID, "fin@x", 0, "again"); err == nil {
		t.Fatal("second open dispute accepted")
	}
	rep, _ := s.Folios.Aging(ctx, tenantID)
	if len(rep.Rows) != 1 || rep.Rows[0].DisputedMinor != 3000 || rep.Rows[0].DisputedFolios != 1 {
		t.Fatalf("ageing with dispute: %+v", rep.Rows)
	}
	before, _ := s.Store.Folios().Get(ctx, tenantID, f.ID)
	if _, err := s.Folios.RunDunning(ctx, tenantID); err != nil {
		t.Fatal(err)
	}
	after, _ := s.Store.Folios().Get(ctx, tenantID, f.ID)
	if len(after.Reminders) != len(before.Reminders) {
		t.Fatal("reminder sent on a disputed statement")
	}
	r, err := s.Folios.ResolveDispute(ctx, tenantID, f.ID, "fin@x", "credit note issued")
	if err != nil || r.Disputed || r.Disputes[0].Resolution != "credit note issued" || r.Disputes[0].ResolvedAt.IsZero() {
		t.Fatalf("resolve: %+v %v", r, err)
	}
	if _, err := s.Folios.ResolveDispute(ctx, tenantID, f.ID, "fin@x", "again"); err == nil {
		t.Fatal("resolved a dispute that was not open")
	}
	rep, _ = s.Folios.Aging(ctx, tenantID)
	if rep.Rows[0].DisputedMinor != 0 {
		t.Fatalf("resolved dispute still in ageing: %+v", rep.Rows)
	}
}

func TestAmendAndTripNotices(t *testing.T) {
	url, mails := fakeMail(t)
	now := time.Now()
	s := testServices(t, Deps{EmailURL: url, SyncNotices: true, TripSecret: "x", Now: func() time.Time { return now }})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	hotel, err := s.Partners.Create(ctx, &model.Partner{ID: NewID(), TenantID: tenantID, Name: "Hotel Miradouro",
		Verticals: []string{"ground"}, Status: "VETTED", PayoutRail: "MANUAL", Email: "reservas@miradouro.example"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Notices.PutSettings(ctx, &model.NoticeSettings{TenantID: tenantID, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	r, err := s.Channels.CreateSourcedRequest(ctx, tenantID, hotel.ID, &SourcedRequestInput{
		GuestName: "Rita Albuquerque", GuestPhone: "+351912345678", GuestEmail: "rita@example.com", GuestLocale: "pt-PT",
		Items: []model.ServiceItem{sourceItem63(s)}, IdempotencyKey: "am-1"})
	if err != nil {
		t.Fatal(err)
	}
	q, _, err := s.Booking.QuoteRequest(ctx, tenantID, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Booking.Confirm(ctx, tenantID, q.ID)
	if err != nil {
		t.Fatal(err)
	}
	n0 := len(mails()) // the confirmation

	if _, err := s.Booking.AmendBooking(ctx, tenantID, b.ID, "ops@x", BookingChange{Notes: ptr("x")}); err == nil {
		t.Fatal("change without a reason accepted")
	}
	same := r.Items[0].Passengers
	if _, err := s.Booking.AmendBooking(ctx, tenantID, b.ID, "ops@x", BookingChange{Passengers: &same, Reason: "r"}); err == nil {
		t.Fatal("change that changes nothing accepted")
	}
	newAt := r.Items[0].PickupAt + 3600
	res, err := s.Booking.AmendBooking(ctx, tenantID, b.ID, "ops@x", BookingChange{PickupAt: &newAt, Notes: ptr("Two large bags"), Reason: "guest's flight moved"})
	if err != nil || len(res.Amendment.Changes) != 2 {
		t.Fatalf("amend: %+v %v", res, err)
	}
	got, _ := s.Store.Requests().Get(ctx, tenantID, r.ID)
	if got.Items[0].PickupAt != newAt || got.Items[0].Notes != "Two large bags" {
		t.Fatalf("change not saved: %+v", got.Items[0])
	}
	bd, _ := s.Booking.Amendments(ctx, tenantID, b.ID)
	list := bd.Amendments
	if bd.Details == nil || bd.Details.Notes != "Two large bags" || len(list) != 1 || list[0].Reason != "guest's flight moved" || list[0].Actor != "ops@x" {
		t.Fatalf("history: %+v", list)
	}
	m := mails()
	if len(m) != n0+1 || !strings.HasPrefix(m[len(m)-1].Subject, "Reserva") || !strings.Contains(m[len(m)-1].Subject, "atualizada") ||
		!strings.Contains(strings.Join(m[len(m)-1].Cc, ","), "reservas@miradouro.example") || !strings.Contains(m[len(m)-1].Body, "Two large bags") {
		t.Fatalf("updated e-mail: %d mails, last %+v", len(m), m[len(m)-1])
	}

	crew := &model.CrewMember{ID: NewID(), TenantID: tenantID, FullName: "David Saianda", Active: true, Vetted: true}
	_ = s.Store.Dispatch().AddCrewMember(ctx, crew)
	fleet := &model.FleetResource{ID: NewID(), TenantID: tenantID, Kind: "VEHICLE", Label: "Mercedes E Class", Active: true, QualityScore: 8}
	_ = s.Store.Dispatch().AddFleetResource(ctx, fleet)
	a, err := s.Dispatch.Assign(ctx, &model.Assignment{TenantID: tenantID, BookingID: b.ID, FleetResourceID: fleet.ID, CrewMemberID: crew.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Dispatch.UpdateStatus(ctx, tenantID, a.ID, "EN_ROUTE_TO_PICKUP"); err != nil {
		t.Fatal(err)
	}
	m = mails()
	ow := m[len(m)-1]
	if !strings.HasPrefix(ow.Subject, "O seu motorista está a caminho") || !strings.Contains(ow.Body, "/track?token=") || !strings.Contains(ow.Body, "David Saianda") {
		t.Fatalf("on-the-way e-mail: %s\n%s", ow.Subject, ow.Body)
	}
	if err := s.Dispatch.UpdateStatus(ctx, tenantID, a.ID, "ARRIVED"); err != nil {
		t.Fatal(err)
	}
	m = mails()
	if ar := m[len(m)-1]; !strings.HasPrefix(ar.Subject, "O seu motorista chegou") {
		t.Fatalf("arrived e-mail: %s", ar.Subject)
	}
	// Each kind can be switched off.
	st := s.Notices.Settings(ctx, tenantID)
	st.ChangedOff = true
	if _, err := s.Notices.PutSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	n1 := len(mails())
	if _, err := s.Booking.AmendBooking(ctx, tenantID, b.ID, "ops@x", BookingChange{Notes: ptr("One bag"), Reason: "update"}); err != nil {
		t.Fatal(err)
	}
	if len(mails()) != n1 {
		t.Fatal("updated e-mail sent while switched off")
	}
}

func ptr[T any](v T) *T { return &v }

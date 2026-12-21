package domain

// DDPortugal guest e-mails: confirmation, chauffeur details before pickup, cancellation with the fee;
// off until switched on; once per key; Portuguese for a Portuguese guest; tiered cancellation fees.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

type sentMail struct {
	To      string   `json:"to"`
	Cc      []string `json:"cc"`
	Subject string   `json:"subject"`
	Body    string   `json:"body"`
	HTML    string   `json:"html"`
	ReplyTo string   `json:"reply_to"`
}

func fakeMail(t *testing.T) (string, func() []sentMail) {
	var mu sync.Mutex
	var got []sentMail
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m sentMail
		_ = json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		got = append(got, m)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"mode":"smtp","message_id":"<x@test>"}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []sentMail { mu.Lock(); defer mu.Unlock(); return append([]sentMail(nil), got...) }
}

func TestGuestNotices(t *testing.T) {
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
	book := func(key string) *model.Booking {
		t.Helper()
		item := sourceItem63(s)
		item.FlightNumber, item.ClientReference, item.ChildSeat = "tp 1351", "EF19670", "1 booster"
		item.Stops = []model.Stop{{Address: "Estádio Alvalade XXI", WaitMinutes: 105}}
		r, err := s.Channels.CreateSourcedRequest(ctx, tenantID, hotel.ID, &SourcedRequestInput{
			GuestName: "Rita Albuquerque", GuestPhone: "+351912345678", GuestEmail: "rita@example.com", GuestLocale: "pt-PT",
			Items: []model.ServiceItem{item}, IdempotencyKey: key})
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
		return b
	}

	// Off until switched on.
	book("n-0")
	if n := len(mails()); n != 0 {
		t.Fatalf("e-mails before the business switched them on: %d", n)
	}
	if _, err := s.Notices.PutSettings(ctx, &model.NoticeSettings{TenantID: tenantID, Enabled: true, CopyTo: "ops@ddp.example",
		ReplyTo: "info@ddp.example", ContactPhone: "+351911000000",
		Terms:       map[string]string{"en": "1. Booking\nCheck your booking.", "pt": "1. Reserva\nVerifique a sua reserva."},
		GroundRules: map[string]string{"en": "Driver waits 15 minutes.", "pt": "O motorista espera 15 minutos."}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Notices.PutSettings(ctx, &model.NoticeSettings{TenantID: tenantID, CopyTo: "not an e-mail"}); err == nil {
		t.Fatal("bad copy-to accepted")
	}

	// Confirmation: Portuguese guest, partner and copy-to on it, details and terms inside.
	b := book("n-1")
	m := mails()
	if len(m) != 1 {
		t.Fatalf("confirmation: %d e-mails", len(m))
	}
	c := m[0]
	cc := strings.Join(c.Cc, ",")
	if c.To != "rita@example.com" || !strings.Contains(cc, "reservas@miradouro.example") || !strings.Contains(cc, "ops@ddp.example") ||
		c.ReplyTo != "info@ddp.example" || !strings.HasPrefix(c.Subject, "Confirmação de reserva") {
		t.Fatalf("confirmation envelope: %+v", c)
	}
	for _, want := range []string{"TP1351", "EF19670", "1 booster", "Estádio Alvalade XXI (espera 1 h 45 min)", "Verifique a sua reserva", "+351911000000", "24 horas antes"} {
		if !strings.Contains(c.Body, want) || !strings.Contains(c.HTML, strings.ReplaceAll(want, "(", "(")) {
			t.Fatalf("confirmation lacks %q:\n%s", want, c.Body)
		}
	}
	// Once per key.
	s.Notices.Dispatch(tenantID, b.ID, model.NoticeConfirmation, model.NoticeConfirmation)
	if len(mails()) != 1 {
		t.Fatal("confirmation sent twice")
	}

	// Chauffeur details: nothing until within 24 h of pickup, then once, with phone, car and plate.
	crew := &model.CrewMember{ID: NewID(), TenantID: tenantID, FullName: "David Saianda", Active: true, Vetted: true}
	_ = s.Store.Dispatch().AddCrewMember(ctx, crew)
	fleet := &model.FleetResource{ID: NewID(), TenantID: tenantID, Kind: "VEHICLE", Label: "Mercedes E Class", Active: true, QualityScore: 8}
	_ = s.Store.Dispatch().AddFleetResource(ctx, fleet)
	if err := s.Dispatch.SetCrewPhone(ctx, tenantID, crew.ID, "+351 961 263 475"); err != nil {
		t.Fatal(err)
	}
	if err := s.Dispatch.SetFleetPlate(ctx, tenantID, fleet.ID, "bc-22-do"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch.Assign(ctx, &model.Assignment{TenantID: tenantID, BookingID: b.ID, FleetResourceID: fleet.ID, CrewMemberID: crew.ID}); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.Notices.SweepChauffeur(ctx, tenantID); n != 0 {
		t.Fatal("chauffeur e-mail 48 h before pickup")
	}
	now = now.Add(30 * time.Hour) // 18 h before pickup
	if n, _ := s.Notices.SweepChauffeur(ctx, tenantID); n != 1 {
		t.Fatalf("chauffeur e-mail inside 24 h: %d", n)
	}
	if n, _ := s.Notices.SweepChauffeur(ctx, tenantID); n != 0 {
		t.Fatal("chauffeur e-mail twice")
	}
	ch := mails()[1]
	for _, want := range []string{"David Saianda", "+351961263475", "BC-22-DO", "Mercedes E Class", "O motorista espera 15 minutos"} {
		if !strings.Contains(ch.Body, want) {
			t.Fatalf("chauffeur e-mail lacks %q:\n%s", want, ch.Body)
		}
	}

	// Cancellation: tiered fee in the e-mail.
	ten, _ := s.Store.Tenants().Get(ctx, tenantID)
	ten.PricingRules.Cancellation = &model.CancellationPolicy{NoShowFeePct: 100, Tiers: []model.CancelTier{{WithinHours: 48, FeePct: 50}, {WithinHours: 24, FeePct: 100}}}
	if _, err := s.Tenants.UpdateConfig(ctx, ten); err != nil {
		t.Fatal(err)
	}
	b2 := book("n-2") // pickup 48 h after the moved clock
	now = now.Add(30 * time.Minute)
	if _, err := s.Booking.Transition(ctx, tenantID, b2.RequestID, model.StateCancelled); err != nil {
		t.Fatal(err)
	}
	m = mails()
	last := m[len(m)-1]
	if !strings.HasPrefix(last.Subject, "Confirmação de cancelamento") || !strings.Contains(last.Body, "Taxa de cancelamento: EUR") || !strings.Contains(last.Body, "(50% de EUR") {
		t.Fatalf("cancellation e-mail: %s\n%s", last.Subject, last.Body)
	}
	// Staff "send again" always goes; preview in English.
	if n, err := s.Notices.Send(ctx, tenantID, b.ID, model.NoticeConfirmation, "manual:1", true); err != nil || n.Status != "sent" {
		t.Fatalf("manual send: %+v %v", n, err)
	}
	subj, _, htm, _, err := s.Notices.Preview(ctx, tenantID, b.ID, model.NoticeConfirmation, "en")
	if err != nil || !strings.HasPrefix(subj, "Reservation confirmation") || !strings.Contains(htm, "Check your booking.") {
		t.Fatalf("preview: %s %v", subj, err)
	}
	list, _ := s.Notices.ForBooking(ctx, tenantID, b.ID)
	if len(list) != 3 { // confirmation, chauffeur, manual
		t.Fatalf("notices recorded: %+v", list)
	}
}

func TestCancellationTiers(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	p := &model.CancellationPolicy{NoShowFeePct: 100, Tiers: []model.CancelTier{{WithinHours: 24, FeePct: 100}, {WithinHours: 48, FeePct: 50}}}
	for _, c := range []struct {
		h    float64
		want int64
	}{{72, 0}, {48.5, 0}, {47, 5000}, {25, 5000}, {23, 10000}, {1, 10000}} {
		_, _, fee, _ := chargeFor(p, 10000, now.Add(time.Duration(c.h*float64(time.Hour))), now, false)
		if fee != c.want {
			t.Fatalf("%.1f h before: fee %d want %d", c.h, fee, c.want)
		}
	}
}

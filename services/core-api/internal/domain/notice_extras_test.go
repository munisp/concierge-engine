package domain

// DDPortugal's current e-mails (2026-12-30): the reservation PDF and calendar entry attached, the logo, account
// number, a greeting, the business's own message, the chauffeur's photo and struck-through cancelled addresses.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

type mailWithFiles struct {
	Subject     string `json:"subject"`
	Body        string `json:"body"`
	HTML        string `json:"html"`
	Attachments []struct {
		Filename    string `json:"filename"`
		ContentType string `json:"content_type"`
		ContentB64  string `json:"content_b64"`
	} `json:"attachments"`
}

func TestNoticeFilesAndExtras(t *testing.T) {
	var mu sync.Mutex
	var got []mailWithFiles
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m mailWithFiles
		_ = json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		got = append(got, m)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"mode":"smtp","message_id":"<x@test>"}`))
	}))
	defer srv.Close()
	mails := func() []mailWithFiles { mu.Lock(); defer mu.Unlock(); return append([]mailWithFiles(nil), got...) }

	now := time.Now()
	s := testServices(t, Deps{EmailURL: srv.URL, SyncNotices: true, TripSecret: "x", Now: func() time.Time { return now }})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	agency, err := s.Partners.Create(ctx, &model.Partner{ID: NewID(), TenantID: tenantID, Name: "Agência Teste",
		Verticals: []string{"ground"}, Status: "VETTED", PayoutRail: "MANUAL", Email: "agencia@agency.example"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Notices.PutSettings(ctx, &model.NoticeSettings{TenantID: tenantID, LogoURL: "http://insecure.example/logo.png"}); err == nil {
		t.Fatal("non-https logo accepted")
	}
	if _, err := s.Notices.PutSettings(ctx, &model.NoticeSettings{TenantID: tenantID, Messages: map[string]string{"nope.en": "x"}}); err == nil {
		t.Fatal("message for an unknown e-mail accepted")
	}
	if _, err := s.Notices.PutSettings(ctx, &model.NoticeSettings{TenantID: tenantID, Enabled: true,
		LogoURL:  "https://cdn.ddp.example/logo.png",
		Messages: map[string]string{"confirmation.en": "Welcome aboard — we look forward to driving you."},
		Terms:    map[string]string{"en": "1. Booking\nPlease check every detail."}}); err != nil {
		t.Fatal(err)
	}
	item := sourceItem63(s)
	item.Stops = []model.Stop{{Address: "Belém Tower", WaitMinutes: 30}}
	item.Hours = 3
	r, err := s.Channels.CreateSourcedRequest(ctx, tenantID, agency.ID, &SourcedRequestInput{
		GuestName: "Test Guest", GuestPhone: "+351910000000", GuestEmail: "guest@example.com", GuestLocale: "en-GB",
		Items: []model.ServiceItem{item}, IdempotencyKey: "files-1"})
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
	ref := strings.ToUpper(b.ID[:8])

	m := mails()
	if len(m) != 1 {
		t.Fatalf("confirmation: %d e-mails", len(m))
	}
	c := m[0]
	for _, want := range []string{"Dear Test Guest,", "Welcome aboard", "Account number: " + strings.ToUpper(agency.ID[:8]), "attached as a PDF", "No chauffeur details yet?"} {
		if !strings.Contains(c.Body, want) {
			t.Fatalf("confirmation lacks %q:\n%s", want, c.Body)
		}
	}
	if !strings.Contains(c.HTML, `<img src="https://cdn.ddp.example/logo.png"`) {
		t.Fatal("logo missing from the e-mail")
	}
	if len(c.Attachments) != 2 || c.Attachments[0].Filename != "Reservation_"+ref+".pdf" || c.Attachments[1].Filename != "confirmation-"+ref+".ics" {
		t.Fatalf("attachments: %+v", c.Attachments)
	}
	pdf, _ := base64.StdEncoding.DecodeString(c.Attachments[0].ContentB64)
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) || !bytes.HasSuffix(pdf, []byte("%%EOF\n")) || !bytes.Contains(pdf, []byte("Bel\xe9m Tower")) ||
		!bytes.Contains(pdf, []byte("Test Guest")) || !bytes.Contains(pdf, []byte("Please check every detail.")) {
		t.Fatalf("reservation PDF content wrong:\n%s", pdf)
	}
	ics, _ := base64.StdEncoding.DecodeString(c.Attachments[1].ContentB64)
	start := time.Unix(item.PickupAt, 0).UTC()
	for _, want := range []string{"BEGIN:VCALENDAR", "METHOD:PUBLISH", "DTSTART:" + start.Format("20060102T150405Z"),
		"DTEND:" + start.Add(3*time.Hour).Format("20060102T150405Z"), "STATUS:CONFIRMED", "END:VCALENDAR\r\n"} {
		if !strings.Contains(string(ics), want) {
			t.Fatalf("calendar entry lacks %q:\n%s", want, ics)
		}
	}
	for _, l := range strings.Split(string(ics), "\r\n") {
		if len(l) > 75 {
			t.Fatalf("calendar line longer than 75 bytes: %q", l)
		}
	}
	files, err := s.Notices.Files(ctx, tenantID, b.ID, model.NoticeConfirmation, "pt")
	if err != nil || len(files) != 2 || !bytes.Contains(files[0].Data, []byte("CONFIRMA\xc7\xc3O DE RESERVA")) {
		t.Fatalf("Portuguese PDF: %v", err)
	}

	// Chauffeur photo in the chauffeur e-mail.
	crew := &model.CrewMember{ID: NewID(), TenantID: tenantID, FullName: "Rui Test", Active: true, Vetted: true}
	_ = s.Store.Dispatch().AddCrewMember(ctx, crew)
	if err := s.Dispatch.SetCrewPhoto(ctx, tenantID, crew.ID, "javascript:alert(1)"); err == nil {
		t.Fatal("non-https photo accepted")
	}
	if err := s.Dispatch.SetCrewPhoto(ctx, tenantID, crew.ID, "https://cdn.ddp.example/rui.jpg"); err != nil {
		t.Fatal(err)
	}
	car := &model.FleetResource{ID: NewID(), TenantID: tenantID, Kind: "VEHICLE", Label: "Mercedes V Class", Active: true, QualityScore: 8}
	_ = s.Store.Dispatch().AddFleetResource(ctx, car)
	if _, err := s.Dispatch.Assign(ctx, &model.Assignment{TenantID: tenantID, BookingID: b.ID, FleetResourceID: car.ID, CrewMemberID: crew.ID}); err != nil {
		t.Fatal(err)
	}
	_, _, htm, _, err := s.Notices.Preview(ctx, tenantID, b.ID, model.NoticeChauffeur, "en")
	if err != nil || !strings.Contains(htm, `<img src="https://cdn.ddp.example/rui.jpg"`) || !strings.Contains(htm, "Chauffeur photo") {
		t.Fatalf("chauffeur photo missing: %v", err)
	}

	// Cancellation: addresses struck through and a calendar cancellation attached.
	if _, err := s.Booking.Transition(ctx, tenantID, r.ID, model.StateCancelled); err != nil {
		t.Fatal(err)
	}
	m = mails()
	last := m[len(m)-1]
	if !strings.HasPrefix(last.Subject, "Cancellation confirmation") || !strings.Contains(last.HTML, "<s>Belém Tower (wait 30 min)</s>") {
		t.Fatalf("cancellation e-mail: %s\n%s", last.Subject, last.HTML)
	}
	if len(last.Attachments) != 1 || last.Attachments[0].Filename != "cancellation-"+ref+".ics" {
		t.Fatalf("cancellation attachments: %+v", last.Attachments)
	}
	ics, _ = base64.StdEncoding.DecodeString(last.Attachments[0].ContentB64)
	if !strings.Contains(string(ics), "METHOD:CANCEL") || !strings.Contains(string(ics), "STATUS:CANCELLED") {
		t.Fatalf("calendar cancellation:\n%s", ics)
	}
}

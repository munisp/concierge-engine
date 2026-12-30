package domain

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

func fakeAdapter(t *testing.T, reply string) (string, func() []map[string]any) {
	var mu sync.Mutex
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		got = append(got, m)
		mu.Unlock()
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		out := []map[string]any{}
		for _, m := range got {
			if m["template"] == "booking_update" || m["to"] != nil { // the tracking-link texts, not other WhatsApp sends
				out = append(out, m)
			}
		}
		return out
	}
}

func TestTrackingLinkByWhatsAppAndSMS(t *testing.T) {
	mailURL, _ := fakeMail(t)
	waURL, wa := fakeAdapter(t, `{"mode":"template","status":200,"sandbox":true}`)
	smsURL, sms := fakeAdapter(t, `{"message_id":"SMS-1"}`)
	now := time.Now()
	s := testServices(t, Deps{EmailURL: mailURL, WhatsAppURL: waURL, SMSURL: smsURL, SyncNotices: true, TripSecret: "x",
		Now: func() time.Time { return now }})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	hotel, _ := s.Partners.Create(ctx, &model.Partner{ID: NewID(), TenantID: tenantID, Name: "Hotel Miradouro",
		Verticals: []string{"ground"}, Status: "VETTED", PayoutRail: "MANUAL"})
	book := func(key, phone string) *model.Booking {
		t.Helper()
		r, err := s.Channels.CreateSourcedRequest(ctx, tenantID, hotel.ID, &SourcedRequestInput{
			GuestName: "Rita Albuquerque " + key, GuestPhone: phone, GuestEmail: key + "@example.com", GuestLocale: "pt-PT",
			Items: []model.ServiceItem{sourceItem63(s)}, IdempotencyKey: key})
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

	// E-mails on, texts off: nothing goes by WhatsApp or SMS.
	if _, err := s.Notices.PutSettings(ctx, &model.NoticeSettings{TenantID: tenantID, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	book("t-0", "+351 912 345 670")
	if len(wa())+len(sms()) != 0 {
		t.Fatalf("texts sent while switched off: %+v %+v", wa(), sms())
	}

	if _, err := s.Notices.PutSettings(ctx, &model.NoticeSettings{TenantID: tenantID, Enabled: true, TrackWhatsApp: true, TrackSMS: true}); err != nil {
		t.Fatal(err)
	}
	b := book("t-1", "+351 912 345 678")
	w, m := wa(), sms()
	// Partner bookings already get a WhatsApp confirmation with the link (channels64), so only the SMS goes here.
	if len(w) != 0 || len(m) != 1 {
		t.Fatalf("confirmation texts: whatsapp %d sms %d", len(w), len(m))
	}
	body, _ := m[0]["body"].(string)
	if m[0]["to"] != "+351912345678" || !strings.Contains(body, "está confirmada") || !strings.Contains(body, "/track?token=") {
		t.Fatalf("sms: %+v", m[0])
	}
	// Once per notice.
	s.Notices.Dispatch(tenantID, b.ID, model.NoticeConfirmation, model.NoticeConfirmation)
	if len(wa()) != 0 || len(sms()) != 1 {
		t.Fatal("texts sent twice")
	}
	// A staff "send again" of the e-mail does not text the guest again.
	if _, err := s.Notices.Send(ctx, tenantID, b.ID, model.NoticeConfirmation, "manual:1", true); err != nil {
		t.Fatal(err)
	}
	if len(wa()) != 0 || len(sms()) != 1 {
		t.Fatal("manual e-mail resend also texted")
	}
	list, _ := s.Notices.ForBooking(ctx, tenantID, b.ID)
	ch := map[string]string{}
	for _, n := range list {
		ch[n.Channel] = n.Status
	}
	if ch["email"] == "" || ch["sms"] != "sent" {
		t.Fatalf("recorded channels: %+v", ch)
	}

	// Chauffeur details: first name and car in the text.
	crew := &model.CrewMember{ID: NewID(), TenantID: tenantID, FullName: "David Saianda", Active: true, Vetted: true}
	_ = s.Store.Dispatch().AddCrewMember(ctx, crew)
	fleet := &model.FleetResource{ID: NewID(), TenantID: tenantID, Kind: "VEHICLE", Label: "Mercedes E Class", Active: true}
	_ = s.Store.Dispatch().AddFleetResource(ctx, fleet)
	_ = s.Dispatch.SetFleetPlate(ctx, tenantID, fleet.ID, "bc-22-do")
	if _, err := s.Dispatch.Assign(ctx, &model.Assignment{TenantID: tenantID, BookingID: b.ID, FleetResourceID: fleet.ID, CrewMemberID: crew.ID}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * time.Hour)
	if n, _ := s.Notices.SweepChauffeur(ctx, tenantID); n != 1 {
		t.Fatalf("chauffeur e-mail: %d", n)
	}
	if w := wa(); len(w) != 1 || w[0]["contact"] != "+351912345678" || !strings.Contains(w[0]["body"].(string), "David") {
		t.Fatalf("chauffeur whatsapp: %+v", w)
	}
	list, _ = s.Notices.ForBooking(ctx, tenantID, b.ID)
	for _, n := range list {
		if n.Channel == "whatsapp" && n.Status != "sandbox" {
			t.Fatalf("whatsapp sandbox status: %+v", n)
		}
	}
	m = sms()
	last, _ := m[len(m)-1]["body"].(string)
	if len(m) != 2 || !strings.Contains(last, "David") || strings.Contains(last, "Saianda") || !strings.Contains(last, "BC-22-DO") || !strings.Contains(last, "/track?token=") {
		t.Fatalf("chauffeur sms: %q", last)
	}

	// No phone on the booking: recorded as not sent, and not an e-mail to follow up.
	b3 := book("t-3", "")
	list, _ = s.Notices.ForBooking(ctx, tenantID, b3.ID)
	skipped := 0
	for _, n := range list {
		if n.Channel != "email" && n.Status == "skipped:no-phone" {
			skipped++
		}
	}
	if skipped != 1 { // the SMS; partner bookings skip our WhatsApp confirmation
		t.Fatalf("no-phone texts: %+v", list)
	}
	fu, _ := s.Notices.FollowUps(ctx, tenantID, 14)
	for _, n := range fu {
		if n.Channel != "email" {
			t.Fatalf("a text in e-mail follow-ups: %+v", n)
		}
	}
}

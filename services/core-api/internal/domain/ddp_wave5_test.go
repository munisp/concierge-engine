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

func TestKPICapture(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	month := s.Now().In(TenantZone(mustTenant(t, s, tenantID), "")).Format("2006-01")
	if _, err := s.KPISettingsPut(ctx, tenantID, "owner", &KPISettings{TargetPct: 120}); err == nil {
		t.Fatal("target over 100% accepted")
	}
	if _, err := s.KPISettingsPut(ctx, tenantID, "owner", &KPISettings{Outside: map[string]int{"2027-13": 1}}); err == nil {
		t.Fatal("bad month accepted")
	}
	cid := outreachClient(t, s, tenantID, "+351910000777", false)
	bookAt(t, s, tenantID, cid, "kpi-1", s.Now().Add(72*time.Hour).Unix(), 2)
	bookAt(t, s, tenantID, cid, "kpi-2", s.Now().Add(96*time.Hour).Unix(), 2)
	bookAt(t, s, tenantID, cid, "kpi-3", s.Now().Add(120*time.Hour).Unix(), 2)
	if _, err := s.KPISettingsPut(ctx, tenantID, "owner", &KPISettings{BaselinePct: 40, TargetPct: 70, Outside: map[string]int{month: 1}}); err != nil {
		t.Fatal(err)
	}
	rep, err := s.KPICaptureReport(ctx, tenantID, 3)
	if err != nil || len(rep.Months) != 3 {
		t.Fatalf("report: %+v %v", rep, err)
	}
	last := rep.Months[2]
	if last.Month != month || last.InPlatform != 3 || last.Outside != 1 || last.SharePct != 75 || !last.MeetsTarget || rep.BaselinePct != 40 {
		t.Fatalf("this month: %+v", last)
	}
	if rep.Months[0].SharePct != -1 {
		t.Fatalf("empty month should have no share: %+v", rep.Months[0])
	}
}

func TestPrivacyAndFallbacks(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	if _, err := s.PrivacyNoticePut(ctx, tenantID, "owner", &PrivacyNotice{Text: map[string]string{"fr": "x"}}); err == nil {
		t.Fatal("unknown language accepted")
	}
	if _, err := s.PrivacyNoticePut(ctx, tenantID, "owner", &PrivacyNotice{Text: map[string]string{"en": "We are the controller.", "pt": "Somos o responsável."}}); err != nil {
		t.Fatal(err)
	}
	if pn, _ := s.PrivacyNoticeGet(ctx, tenantID); pn.Text["pt"] != "Somos o responsável." {
		t.Fatalf("notice: %+v", pn)
	}
	ten := mustTenant(t, s, tenantID)
	ten.RetentionConfig = model.RetentionConfig{GeoStampsDays: 30, MessageBodiesDays: -1}
	if r := RetentionInForce(ten); r.Locations != 30 || r.Messages != 0 || r.Ads != RetentionDefaultAttributionDays {
		t.Fatalf("retention: %+v", r)
	}
	if err := s.FallbacksPut(ctx, tenantID, "owner", map[string]string{"nope": "x"}); err == nil {
		t.Fatal("unknown service accepted")
	}
	if err := s.FallbacksPut(ctx, tenantID, "owner", map[string]string{"email": "Call the guest."}); err != nil {
		t.Fatal(err)
	}
	fb, _ := s.FallbacksGet(ctx, tenantID)
	if fb["email"] != "Call the guest." || !strings.Contains(fb["payments"], "bank transfer") {
		t.Fatalf("fallbacks: %v", fb)
	}
}

func TestIntegrationHealth(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"status":"ok","sandbox":false}`)) }))
	defer up.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer down.Close()
	s := testServices(t, Deps{EmailURL: up.URL, WhatsAppURL: down.URL})
	got, err := s.IntegrationHealth(context.Background(), seedTenant(t, s))
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]ServiceHealth{}
	for _, h := range got {
		by[h.Key] = h
	}
	if by["email"].State != "ok" || by["whatsapp"].State != "down" || by["flights"].State != "not_connected" || by["invoicing"].State != "not_connected" {
		t.Fatalf("health: %+v", got)
	}
	if !strings.Contains(by["whatsapp"].Fallback, "business phone") {
		t.Fatalf("no manual procedure: %+v", by["whatsapp"])
	}
}

// fakeInvoiceXpress follows InvoiceXpress API v2: POST /invoices.json (201, draft), PUT change-state (200, final).
func fakeInvoiceXpress(t *testing.T, key string) (*httptest.Server, func() []map[string]any) {
	var mu sync.Mutex
	var created []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != key {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/invoices.json":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			created = append(created, body)
			mu.Unlock()
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"invoice":{"id":2137287,"status":"draft","sequence_number":"","atcud":"N/D"}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/invoices/2137287/change-state.json":
			_, _ = w.Write([]byte(`{"invoice":{"id":2137287,"status":"final","sequence_number":"5/A","inverted_sequence_number":"A/5","atcud":"ABCD1234-5","permalink":"https://www.app.invoicexpress.com/documents/abc"}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []map[string]any { mu.Lock(); defer mu.Unlock(); return created }
}

func TestIssueCertifiedInvoice(t *testing.T) {
	srv, created := fakeInvoiceXpress(t, "k-test")
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	setTenantTax(t, s, tenantID, model.TaxConfig{Engine: "flat", Country: "PT", VATRateBP: 600, PricesIncludeTax: true})
	_, f := deskPartner67(t, s, tenantID, "Cert Hotel", "+31695557012", "inv-c", 40*24*time.Hour)
	got, _ := s.Store.Folios().Get(ctx, tenantID, f.ID)

	t.Setenv("CE_INVOICEXPRESS_ACCOUNT", "")
	if _, err := s.Invoicing.IssueCertified(ctx, tenantID, "fin", got.Period, "statement", f.ID); err == nil || !strings.Contains(err.Error(), "by hand") {
		t.Fatalf("not connected: %v", err)
	}
	t.Setenv("CE_INVOICEXPRESS_ACCOUNT", "ddp")
	t.Setenv("CE_INVOICEXPRESS_API_KEY", "k-test")
	t.Setenv("CE_INVOICEXPRESS_BASE_URL", srv.URL)
	if _, err := s.Invoicing.IssueCertified(ctx, tenantID, "fin", got.Period, "statement", f.ID); err == nil {
		t.Fatal("invoice issued without the partner's NIF") // the row has a problem until billing details are set
	}
	if _, err := s.Invoicing.PutBilling(ctx, tenantID, "fin", model.BillingDetails{PartyID: f.PartnerID, LegalName: "Hotel Cert Lda", TaxID: "501964843", Country: "PT", City: "Lisboa"}); err != nil {
		t.Fatal(err)
	}
	ref, err := s.Invoicing.IssueCertified(ctx, tenantID, "fin", got.Period, "statement", f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ref.Number != "FT A/5 · ATCUD ABCD1234-5" || ref.Provider != "InvoiceXpress" || ref.URL != "https://www.app.invoicexpress.com/documents/abc" {
		t.Fatalf("recorded: %+v", ref)
	}
	c := created()
	inv := c[0]["invoice"].(map[string]any)
	cl := inv["client"].(map[string]any)
	item := inv["items"].([]any)[0].(map[string]any)
	if cl["fiscal_id"] != "501964843" || cl["name"] != "Hotel Cert Lda" || cl["country"] != "Portugal" ||
		item["tax"].(map[string]any)["name"] != "IVA6" || !strings.Contains(inv["date"].(string), "/") {
		t.Fatalf("sent to InvoiceXpress: %v", inv)
	}
	if _, err := s.Invoicing.IssueCertified(ctx, tenantID, "fin", got.Period, "statement", f.ID); err == nil || !strings.Contains(err.Error(), "already has invoice") {
		t.Fatalf("issued twice: %v", err)
	}
	t.Setenv("CE_INVOICEXPRESS_API_KEY", "wrong")
	if h, _ := s.IntegrationHealth(ctx, tenantID); func() string {
		for _, x := range h {
			if x.Key == "invoicing" {
				return x.State + " " + x.Detail
			}
		}
		return ""
	}() != "down the invoicing program refuses the key" {
		t.Fatalf("health with a wrong key: %+v", h)
	}
}
